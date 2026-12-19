package review

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/RidwanRamdhani/ppkpt-backend/internal/audit"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/auth"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/evidence"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/letter"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/platform/db"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/platform/httpx"
	"github.com/jackc/pgx/v5"
)

// Berita Acara Pengaduan (BAP) dibuat sistem dari data kasus, bukan
// diunggah. Satgas PJ membuka draf yang sudah terisi otomatis, melengkapi
// data yang tidak tersimpan di sistem (mis. tempat/tanggal lahir, waktu
// kejadian, nomor BAP), mempratinjau PDF, lalu menyimpannya sebagai berkas
// kategori BAI sehingga tetap tampil dan dapat diunduh seperti sebelumnya.

const (
	maxMinutesShortRunes = 200
	maxMinutesLongRunes  = 5000
	maxMinutesPeople     = 10
	maxMinutesChronology = 50
)

// MinutesPerson adalah identitas satu pihak pada berita acara.
type MinutesPerson struct {
	Name     string `json:"name"`
	Gender   string `json:"gender"`
	IDNumber string `json:"id_number"`
	Unit     string `json:"unit"`
	Relation string `json:"relation"`
	Campus   string `json:"campus"`
	Phone    string `json:"phone"`
	Birth    string `json:"birth"`
}

// MinutesChronology adalah satu baris rincian kejadian.
type MinutesChronology struct {
	Time        string `json:"time"`
	Description string `json:"description"`
}

// MinutesInput adalah isi berita acara. GET draft mengembalikannya terisi
// dari data kasus; POST preview dan POST simpan menerimanya kembali setelah
// diubah Satgas.
type MinutesInput struct {
	Number  string `json:"number"`
	Subject string `json:"subject"`

	Reporter MinutesPerson   `json:"reporter"`
	Accused  []MinutesPerson `json:"accused"`
	Victims  []MinutesPerson `json:"victims"`

	IncidentDate     string              `json:"incident_date"`
	IncidentLocation string              `json:"incident_location"`
	IncidentTime     string              `json:"incident_time"`
	ViolenceTypes    string              `json:"violence_types"`
	Chronology       []MinutesChronology `json:"chronology"`

	EvidenceTypes string `json:"evidence_types"`
	EvidenceNote  string `json:"evidence_note"`

	ReportedElsewhere bool   `json:"reported_elsewhere"`
	ReportedTo        string `json:"reported_to"`
	Efforts           string `json:"efforts"`

	Expectation string `json:"expectation"`

	ReporterName   string `json:"reporter_name"`
	Author         string `json:"author"`
	Attachments    string `json:"attachments"`
	AcknowledgedBy string `json:"acknowledged_by"`

	// SavedAt terisi bila draf berasal dari isian berita acara terakhir yang
	// disimpan untuk kasus ini (bukan dari data kasus). Diabaikan saat render.
	SavedAt *time.Time `json:"saved_at,omitempty"`
}

// MinutesResult adalah respons POST /api/cases/{id}/minutes.
type MinutesResult struct {
	EvidenceID   int64     `json:"evidence_id"`
	OriginalName string    `json:"original_name"`
	SizeBytes    int64     `json:"size_bytes"`
	CreatedAt    time.Time `json:"created_at"`
}

// MinutesDraft mengembalikan isi berita acara untuk form. Bila kasus sudah
// pernah dibuatkan berita acara, isian terakhir dikembalikan agar data yang
// dilengkapi manual (mis. nomor WA terlapor, tempat/tanggal lahir) tidak perlu
// diketik ulang. fresh=true selalu menyusun ulang dari data kasus. Hanya PJ
// yang boleh membuat berita acara.
func (s *Service) MinutesDraft(ctx context.Context, actor Actor, reportID int64, fresh bool) (MinutesInput, error) {
	if _, err := s.requireMinutesWriter(ctx, actor, reportID); err != nil {
		return MinutesInput{}, err
	}
	if !fresh {
		saved, ok, err := s.loadSavedMinutes(ctx, reportID)
		if err != nil {
			return MinutesInput{}, err
		}
		if ok {
			return saved, nil
		}
	}
	return s.loadMinutesDraft(ctx, actor, reportID)
}

// loadSavedMinutes membaca isian berita acara terakhir yang disimpan.
func (s *Service) loadSavedMinutes(ctx context.Context, reportID int64) (MinutesInput, bool, error) {
	var (
		raw     []byte
		savedAt time.Time
	)
	err := s.pool.QueryRow(ctx,
		`SELECT data, updated_at FROM case_minutes_drafts WHERE report_id = $1`, reportID).Scan(&raw, &savedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return MinutesInput{}, false, nil
	}
	if err != nil {
		return MinutesInput{}, false, fmt.Errorf("review: baca isian berita acara: %w", err)
	}
	var saved MinutesInput
	if err := json.Unmarshal(raw, &saved); err != nil {
		return MinutesInput{}, false, fmt.Errorf("review: baca isian berita acara: %w", err)
	}
	if saved.Accused == nil {
		saved.Accused = []MinutesPerson{}
	}
	if saved.Victims == nil {
		saved.Victims = []MinutesPerson{}
	}
	if saved.Chronology == nil {
		saved.Chronology = []MinutesChronology{}
	}
	saved.SavedAt = &savedAt
	return saved, true, nil
}

// PreviewMinutes merender PDF berita acara tanpa menyimpan apa pun.
func (s *Service) PreviewMinutes(ctx context.Context, actor Actor, reportID int64, input MinutesInput) ([]byte, string, error) {
	access, err := s.requireMinutesWriter(ctx, actor, reportID)
	if err != nil {
		return nil, "", err
	}
	clean, err := input.normalize()
	if err != nil {
		return nil, "", err
	}
	caseNumber := strings.TrimSpace(access.caseNumber)
	pdf, err := letter.RenderBAP(clean.toBAP(caseNumber))
	if err != nil {
		return nil, "", fmt.Errorf("review: render berita acara: %w", err)
	}
	return pdf, letter.BAPFileName(caseNumber), nil
}

// SaveMinutes merender berita acara dan menyimpannya sebagai berkas BAI.
func (s *Service) SaveMinutes(ctx context.Context, actor Actor, reportID int64, input MinutesInput, ip string) (MinutesResult, error) {
	pdf, filename, err := s.PreviewMinutes(ctx, actor, reportID, input)
	if err != nil {
		return MinutesResult{}, err
	}
	clean, err := input.normalize()
	if err != nil {
		return MinutesResult{}, err
	}
	clean.SavedAt = nil
	cleanJSON, err := json.Marshal(clean)
	if err != nil {
		return MinutesResult{}, fmt.Errorf("review: susun isian berita acara: %w", err)
	}
	if s.evidence == nil {
		return MinutesResult{}, errors.New("review: layanan evidence tidak tersedia")
	}

	stored, cleanup, err := s.evidence.StoreGenerated(ctx, filename, "application/pdf", ".pdf", pdf)
	if err != nil {
		return MinutesResult{}, err
	}
	committed := false
	defer func() {
		if !committed {
			cleanup()
		}
	}()

	var result MinutesResult
	err = db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		current, err := s.requireAssignee(ctx, tx, reportID, actor.UserID)
		if err != nil {
			return err
		}
		if !caseEvidenceWritable(current.status) {
			return httpx.ErrConflict("Berita acara tidak dapat dibuat pada tahap kasus ini.")
		}
		if err := s.evidence.SaveMetadata(ctx, tx, reportID, evidence.CategoryBAI, stored, &actor.UserID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx,
			`SELECT id, uploaded_at FROM evidences WHERE stored_name = $1`,
			stored[0].StoredName).Scan(&result.EvidenceID, &result.CreatedAt); err != nil {
			return fmt.Errorf("review: baca berita acara tersimpan: %w", err)
		}
		// Isian disimpan agar berita acara berikutnya terisi dengan data yang
		// sudah dilengkapi Satgas.
		if _, err := tx.Exec(ctx, `
			INSERT INTO case_minutes_drafts (report_id, data, updated_by, updated_at)
			VALUES ($1, $2, $3, now())
			ON CONFLICT (report_id) DO UPDATE
			SET data = EXCLUDED.data, updated_by = EXCLUDED.updated_by, updated_at = now()`,
			reportID, cleanJSON, actor.UserID); err != nil {
			return fmt.Errorf("review: simpan isian berita acara: %w", err)
		}
		return s.audit.Log(ctx, tx, audit.Event{
			ActorType: audit.ActorUser,
			UserID:    &actor.UserID,
			Action:    audit.ActionMinutesGenerated,
			Entity:    "report",
			EntityID:  &reportID,
			IP:        ip,
			Detail: map[string]any{
				"evidence_id": result.EvidenceID,
				"size_bytes":  len(pdf),
			},
		})
	})
	if err != nil {
		return MinutesResult{}, err
	}
	committed = true
	result.OriginalName = stored[0].OriginalName
	result.SizeBytes = stored[0].SizeBytes
	return result, nil
}

// requireMinutesWriter memastikan pemanggil adalah PJ dan tahap kasus masih
// boleh ditambah berkas (sama seperti unggahan BAI sebelumnya).
func (s *Service) requireMinutesWriter(ctx context.Context, actor Actor, reportID int64) (caseAccess, error) {
	if actor.Role != auth.RoleSatgas {
		return caseAccess{}, httpx.ErrForbidden()
	}
	access, err := s.requireAssignee(ctx, s.pool, reportID, actor.UserID)
	if err != nil {
		return caseAccess{}, err
	}
	if !caseEvidenceWritable(access.status) {
		return caseAccess{}, httpx.ErrConflict("Berita acara tidak dapat dibuat pada tahap kasus ini.")
	}
	return access, nil
}

// normalize merapikan spasi dan memvalidasi kelengkapan serta panjang
// setiap isian. Seluruh isian yang tampil di form wajib terisi; satu-satunya
// yang kondisional adalah "Pihak yang dihubungi" (wajib bila sudah melapor
// ke pihak lain).
func (in MinutesInput) normalize() (MinutesInput, error) {
	const required = "Wajib diisi."
	fields := make(map[string]string)
	check := func(field string, value string, maxRunes int, multiline bool) {
		checkMinutesText(fields, field, value, maxRunes, multiline)
	}
	short := func(field string, value *string) {
		*value = strings.TrimSpace(*value)
		if *value == "" {
			fields[field] = required
			return
		}
		check(field, *value, maxMinutesShortRunes, false)
	}
	long := func(field string, value *string) {
		*value = strings.TrimSpace(strings.ReplaceAll(*value, "\r\n", "\n"))
		if *value == "" {
			fields[field] = required
			return
		}
		check(field, *value, maxMinutesLongRunes, true)
	}
	// optionalShort untuk isian yang tidak dirender di form (hubungan terlapor).
	optionalShort := func(field string, value *string) {
		*value = strings.TrimSpace(*value)
		if *value != "" {
			check(field, *value, maxMinutesShortRunes, false)
		}
	}
	person := func(prefix string, p *MinutesPerson, requireRelation bool) {
		short(prefix+".name", &p.Name)
		short(prefix+".gender", &p.Gender)
		short(prefix+".id_number", &p.IDNumber)
		short(prefix+".unit", &p.Unit)
		if requireRelation {
			short(prefix+".relation", &p.Relation)
		} else {
			optionalShort(prefix+".relation", &p.Relation)
		}
		short(prefix+".campus", &p.Campus)
		short(prefix+".phone", &p.Phone)
		short(prefix+".birth", &p.Birth)
	}

	short("number", &in.Number)
	short("subject", &in.Subject)
	person("reporter", &in.Reporter, true)
	if len(in.Accused) == 0 {
		fields["accused"] = "Minimal satu terlapor."
	} else if len(in.Accused) > maxMinutesPeople {
		fields["accused"] = fmt.Sprintf("Maksimal %d terlapor.", maxMinutesPeople)
	}
	if len(in.Victims) == 0 {
		fields["victims"] = "Minimal satu korban."
	} else if len(in.Victims) > maxMinutesPeople {
		fields["victims"] = fmt.Sprintf("Maksimal %d korban.", maxMinutesPeople)
	}
	in.Accused = append([]MinutesPerson(nil), in.Accused...)
	for i := range in.Accused {
		// Hubungan dengan korban tidak dirender pada identitas terlapor.
		person(fmt.Sprintf("accused.%d", i), &in.Accused[i], false)
	}
	in.Victims = append([]MinutesPerson(nil), in.Victims...)
	for i := range in.Victims {
		person(fmt.Sprintf("victims.%d", i), &in.Victims[i], true)
	}

	// Tanggal, lokasi, dan waktu boleh beberapa baris (satu per kejadian).
	long("incident_date", &in.IncidentDate)
	long("incident_location", &in.IncidentLocation)
	long("incident_time", &in.IncidentTime)
	short("violence_types", &in.ViolenceTypes)
	if len(in.Chronology) == 0 {
		fields["chronology"] = "Minimal satu baris kronologi."
	} else if len(in.Chronology) > maxMinutesChronology {
		fields["chronology"] = fmt.Sprintf("Maksimal %d baris kronologi.", maxMinutesChronology)
	}
	rows := make([]MinutesChronology, 0, len(in.Chronology))
	for i, row := range in.Chronology {
		short(fmt.Sprintf("chronology.%d.time", i), &row.Time)
		long(fmt.Sprintf("chronology.%d.description", i), &row.Description)
		rows = append(rows, row)
	}
	in.Chronology = rows

	long("evidence_types", &in.EvidenceTypes)
	long("evidence_note", &in.EvidenceNote)
	in.ReportedTo = strings.TrimSpace(in.ReportedTo)
	if in.ReportedElsewhere && in.ReportedTo == "" {
		fields["reported_to"] = "Wajib diisi bila sudah melapor ke pihak lain."
	} else {
		check("reported_to", in.ReportedTo, maxMinutesShortRunes, false)
	}
	long("efforts", &in.Efforts)
	long("expectation", &in.Expectation)
	short("reporter_name", &in.ReporterName)
	short("author", &in.Author)
	long("attachments", &in.Attachments)
	short("acknowledged_by", &in.AcknowledgedBy)

	if len(fields) > 0 {
		appErr := httpx.ErrValidation("Isi berita acara belum lengkap atau tidak valid.")
		appErr.Fields = fields
		return MinutesInput{}, appErr
	}
	return in, nil
}

// checkMinutesText membatasi panjang dan karakter kontrol. Baris baru hanya
// diizinkan pada isian panjang.
func checkMinutesText(fields map[string]string, field, value string, maxRunes int, multiline bool) {
	switch {
	case utf8.RuneCountInString(value) > maxRunes:
		fields[field] = fmt.Sprintf("Maksimal %d karakter.", maxRunes)
	case strings.IndexFunc(value, func(r rune) bool {
		return unicode.IsControl(r) && !(multiline && r == '\n')
	}) >= 0:
		fields[field] = "Mengandung karakter yang tidak diizinkan."
	}
}

func (in MinutesInput) toBAP(caseNumber string) letter.BAPData {
	person := func(p MinutesPerson) letter.BAPPerson {
		return letter.BAPPerson{
			Name: p.Name, Gender: p.Gender, IDNumber: p.IDNumber, Unit: p.Unit,
			Relation: p.Relation, Campus: p.Campus, Phone: p.Phone, Birth: p.Birth,
		}
	}
	people := func(list []MinutesPerson) []letter.BAPPerson {
		out := make([]letter.BAPPerson, len(list))
		for i, p := range list {
			out[i] = person(p)
		}
		return out
	}
	chronology := make([]letter.BAPChronology, len(in.Chronology))
	for i, row := range in.Chronology {
		chronology[i] = letter.BAPChronology{Time: row.Time, Description: row.Description}
	}
	return letter.BAPData{
		CaseNumber:        caseNumber,
		Number:            in.Number,
		Subject:           in.Subject,
		Reporter:          person(in.Reporter),
		Accused:           people(in.Accused),
		Victims:           people(in.Victims),
		IncidentDate:      in.IncidentDate,
		IncidentLocation:  in.IncidentLocation,
		IncidentTime:      in.IncidentTime,
		ViolenceTypes:     in.ViolenceTypes,
		Chronology:        chronology,
		EvidenceTypes:     in.EvidenceTypes,
		EvidenceNote:      in.EvidenceNote,
		ReportedElsewhere: in.ReportedElsewhere,
		ReportedTo:        in.ReportedTo,
		Efforts:           in.Efforts,
		Expectation:       in.Expectation,
		ReporterName:      in.ReporterName,
		Author:            in.Author,
		Attachments:       in.Attachments,
		AcknowledgedBy:    in.AcknowledgedBy,
	}
}

// ---------------------------------------------------------------------------
// Draf otomatis dari data kasus
// ---------------------------------------------------------------------------

var genderLabels = map[string]string{
	"PEREMPUAN": "Perempuan",
	"LAKI_LAKI": "Laki-laki",
	"LAINNYA":   "Lainnya",
}

func genderLabel(code *string) string {
	if code == nil {
		return ""
	}
	if label, ok := genderLabels[*code]; ok {
		return label
	}
	return *code
}

func str(value *string) string {
	if value == nil {
		return ""
	}
	return strings.TrimSpace(*value)
}

// unitOf menggabungkan program studi dan fakultas/unit kerja.
func unitOf(program, faculty *string) string {
	parts := make([]string, 0, 2)
	for _, v := range []string{str(program), str(faculty)} {
		if v != "" {
			parts = append(parts, v)
		}
	}
	return strings.Join(parts, " / ")
}

func formatDay(t time.Time) string {
	return letter.FormatDate(t)
}

func (s *Service) loadMinutesDraft(ctx context.Context, actor Actor, reportID int64) (MinutesInput, error) {
	var (
		draft                                   MinutesInput
		caseNumber                              string
		reporterIsVictim, reportedElsewhere     bool
		reportedTo, efforts, expectation        *string
		additional                              *string
		rName, rGender, rID, rInst, rFac, rProg *string
		rPhone, rBirth, rRelation               *string
	)
	err := s.pool.QueryRow(ctx, `
		SELECT r.case_number, r.reporter_is_victim, r.reported_elsewhere, r.reported_to,
		       r.efforts_made, r.expectation, r.additional_description,
		       rp.name, rp.gender, rp.id_number, rp.institution, rp.faculty, rp.program, rp.phone,
		       rp.birth_info, rp.relation_to_victim
		FROM reports r
		LEFT JOIN reporters rp ON rp.report_id = r.id
		WHERE r.id = $1`, reportID).Scan(
		&caseNumber, &reporterIsVictim, &reportedElsewhere, &reportedTo, &efforts, &expectation, &additional,
		&rName, &rGender, &rID, &rInst, &rFac, &rProg, &rPhone, &rBirth, &rRelation)
	if errors.Is(err, pgx.ErrNoRows) {
		return MinutesInput{}, httpx.ErrNotFound()
	}
	if err != nil {
		return MinutesInput{}, fmt.Errorf("review: baca kasus untuk berita acara: %w", err)
	}

	draft.Reporter = MinutesPerson{
		Name:     str(rName),
		Gender:   genderLabel(rGender),
		IDNumber: str(rID),
		Unit:     unitOf(rProg, rFac),
		Campus:   str(rInst),
		Phone:    str(rPhone),
		Birth:    str(rBirth),
		Relation: str(rRelation),
	}
	if reporterIsVictim {
		draft.Reporter.Relation = "Korban (melapor sendiri)"
	}
	draft.ReporterName = draft.Reporter.Name
	draft.ReportedElsewhere = reportedElsewhere
	draft.ReportedTo = str(reportedTo)
	draft.Efforts = str(efforts)
	draft.Expectation = str(expectation)

	// Pihak terlapor dan korban.
	rows, err := s.pool.Query(ctx, `
		SELECT party_type, name, gender, id_number, institution, faculty, program, contact, relation_to_other,
		       birth_info
		FROM parties
		WHERE report_id = $1 AND party_type IN ('TERLAPOR', 'KORBAN')
		ORDER BY id`, reportID)
	if err != nil {
		return MinutesInput{}, fmt.Errorf("review: baca pihak untuk berita acara: %w", err)
	}
	for rows.Next() {
		var (
			partyType                             string
			name, gender, id, inst, fac, prog, ct *string
			relation, birth                       *string
		)
		if err := rows.Scan(&partyType, &name, &gender, &id, &inst, &fac, &prog, &ct, &relation, &birth); err != nil {
			rows.Close()
			return MinutesInput{}, fmt.Errorf("review: baca pihak untuk berita acara: %w", err)
		}
		p := MinutesPerson{
			Name: str(name), Gender: genderLabel(gender), IDNumber: str(id),
			Unit: unitOf(prog, fac), Campus: str(inst), Phone: str(ct), Birth: str(birth),
		}
		if partyType == "KORBAN" {
			p.Relation = str(relation)
			draft.Victims = append(draft.Victims, p)
		} else {
			draft.Accused = append(draft.Accused, p)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return MinutesInput{}, fmt.Errorf("review: iterasi pihak berita acara: %w", err)
	}
	if len(draft.Victims) == 0 && reporterIsVictim {
		victim := draft.Reporter
		victim.Relation = ""
		draft.Victims = []MinutesPerson{victim}
	}
	if draft.Accused == nil {
		draft.Accused = []MinutesPerson{}
	}
	if draft.Victims == nil {
		draft.Victims = []MinutesPerson{}
	}

	// Kejadian: setiap kejadian menjadi satu baris rincian. Bila lebih dari
	// satu, tanggal dan lokasi kejadian mencantumkan semuanya dengan nomor yang
	// sama seperti tabel rincian.
	rows, err = s.pool.Query(ctx, `
		SELECT date_start, date_end, location, description, COALESCE(time_info, '')
		FROM incidents WHERE report_id = $1
		ORDER BY date_start, id`, reportID)
	if err != nil {
		return MinutesInput{}, fmt.Errorf("review: baca kejadian untuk berita acara: %w", err)
	}
	draft.Chronology = []MinutesChronology{}
	var dates, locations, times []string
	anyTime := false
	for rows.Next() {
		var (
			start       time.Time
			end         *time.Time
			location    string
			description string
			timeInfo    string
		)
		if err := rows.Scan(&start, &end, &location, &description, &timeInfo); err != nil {
			rows.Close()
			return MinutesInput{}, fmt.Errorf("review: baca kejadian untuk berita acara: %w", err)
		}
		when := formatDay(start)
		if end != nil && !end.Equal(start) {
			when += " – " + formatDay(*end)
		}
		timeInfo = strings.TrimSpace(timeInfo)
		anyTime = anyTime || timeInfo != ""
		dates = append(dates, when)
		locations = append(locations, strings.TrimSpace(location))
		times = append(times, timeInfo)
		// Kolom Waktu tabel memuat tanggal dan jam (bila diisi pelapor).
		rowTime := when
		if timeInfo != "" {
			rowTime += ", " + timeInfo
		}
		draft.Chronology = append(draft.Chronology, MinutesChronology{Time: rowTime, Description: strings.TrimSpace(description)})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return MinutesInput{}, fmt.Errorf("review: iterasi kejadian berita acara: %w", err)
	}
	draft.IncidentDate = numberedList(dates)
	draft.IncidentLocation = numberedList(locations)
	if anyTime {
		draft.IncidentTime = numberedList(times)
	}

	// Jenis kekerasan dari master pelanggaran.
	var violations []string
	if err := s.pool.QueryRow(ctx, `
		SELECT COALESCE(array_agg(v.label ORDER BY v.label), '{}')
		FROM report_violations rv
		JOIN ppkpt_master.violations v ON v.id = rv.violation_id
		WHERE rv.report_id = $1`, reportID).Scan(&violations); err != nil {
		return MinutesInput{}, fmt.Errorf("review: baca jenis kekerasan: %w", err)
	}
	draft.ViolenceTypes = strings.Join(violations, ", ")

	// Ringkasan bukti dari berkas pelapor dan tautan.
	evidenceTypes, evidenceNote, err := s.evidenceSummary(ctx, reportID)
	if err != nil {
		return MinutesInput{}, err
	}
	draft.EvidenceTypes = evidenceTypes
	// Penjelasan bukti: deskripsi tambahan pelapor, lalu keterangan tautan.
	notes := make([]string, 0, 2)
	if d := str(additional); d != "" {
		notes = append(notes, d)
	}
	if evidenceNote != "" {
		notes = append(notes, evidenceNote)
	}
	draft.EvidenceNote = strings.Join(notes, "\n")

	// Pembuat laporan = PJ; "Mengetahui" = Ketua Satgas pada surat tugas
	// terakhir kasus ini (bila ada).
	if err := s.pool.QueryRow(ctx, `SELECT name FROM users WHERE id = $1`, actor.UserID).Scan(&draft.Author); err != nil {
		return MinutesInput{}, fmt.Errorf("review: baca pembuat berita acara: %w", err)
	}
	var chair *string
	err = s.pool.QueryRow(ctx, `
		SELECT chair_name FROM assignment_letters
		WHERE case_id = $1 ORDER BY created_at DESC, id DESC LIMIT 1`, reportID).Scan(&chair)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return MinutesInput{}, fmt.Errorf("review: baca ketua satgas: %w", err)
	}
	draft.AcknowledgedBy = str(chair)

	caseNumber = strings.TrimSpace(caseNumber)
	draft.Subject = "Pengaduan dugaan kekerasan (kasus " + caseNumber + ")"
	if draft.ViolenceTypes != "" {
		draft.Subject = "Pengaduan dugaan " + strings.ToLower(draft.ViolenceTypes) + " (kasus " + caseNumber + ")"
	}
	return draft, nil
}

// numberedList menulis satu nilai apa adanya, atau beberapa nilai sebagai
// daftar bernomor satu per baris ("1. ...").
func numberedList(values []string) string {
	switch len(values) {
	case 0:
		return ""
	case 1:
		return values[0]
	}
	lines := make([]string, len(values))
	for i, v := range values {
		if v == "" {
			v = "-"
		}
		lines[i] = fmt.Sprintf("%d. %s", i+1, v)
	}
	return strings.Join(lines, "\n")
}

// evidenceSummary menyusun jenis bukti dari tipe berkas pelapor dan tautan.
func (s *Service) evidenceSummary(ctx context.Context, reportID int64) (string, string, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT mime_type, count(*) FROM evidences
		WHERE report_id = $1 AND category = 'BUKTI'
		GROUP BY mime_type`, reportID)
	if err != nil {
		return "", "", fmt.Errorf("review: baca bukti untuk berita acara: %w", err)
	}
	counts := map[string]int{}
	order := []string{"Foto", "Video", "Rekaman suara", "Dokumen", "Berkas lain"}
	for rows.Next() {
		var (
			mime  string
			count int
		)
		if err := rows.Scan(&mime, &count); err != nil {
			rows.Close()
			return "", "", fmt.Errorf("review: baca bukti untuk berita acara: %w", err)
		}
		switch {
		case strings.HasPrefix(mime, "image/"):
			counts["Foto"] += count
		case strings.HasPrefix(mime, "video/"):
			counts["Video"] += count
		case strings.HasPrefix(mime, "audio/"):
			counts["Rekaman suara"] += count
		case mime == "application/pdf" || strings.Contains(mime, "document") || strings.Contains(mime, "msword"):
			counts["Dokumen"] += count
		default:
			counts["Berkas lain"] += count
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return "", "", fmt.Errorf("review: iterasi bukti berita acara: %w", err)
	}

	var linkNotes []string
	var links int
	rows, err = s.pool.Query(ctx, `
		SELECT COALESCE(note, '') FROM report_evidence_links WHERE report_id = $1 ORDER BY id`, reportID)
	if err != nil {
		return "", "", fmt.Errorf("review: baca tautan bukti: %w", err)
	}
	for rows.Next() {
		var note string
		if err := rows.Scan(&note); err != nil {
			rows.Close()
			return "", "", fmt.Errorf("review: baca tautan bukti: %w", err)
		}
		links++
		if note = strings.TrimSpace(note); note != "" {
			linkNotes = append(linkNotes, note)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return "", "", fmt.Errorf("review: iterasi tautan bukti: %w", err)
	}

	parts := make([]string, 0, len(order)+1)
	for _, kind := range order {
		if n := counts[kind]; n > 0 {
			parts = append(parts, fmt.Sprintf("%s (%d berkas)", kind, n))
		}
	}
	if links > 0 {
		parts = append(parts, fmt.Sprintf("Tautan (%d)", links))
	}
	return strings.Join(parts, ", "), strings.Join(linkNotes, "; "), nil
}
