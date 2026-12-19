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
	"github.com/RidwanRamdhani/ppkpt-backend/internal/deadline"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/evidence"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/letter"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/numbering"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/platform/db"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/platform/httpx"
	"github.com/jackc/pgx/v5"
)

// Berita Acara Pengaduan (BAP) dibuat sistem dari data kasus, bukan
// diunggah. Satgas PJ membuka draf yang sudah terisi otomatis, melengkapi
// data yang tidak tersimpan di sistem (mis. tempat/tanggal lahir, waktu
// kejadian), mempratinjau PDF, lalu menyimpannya sebagai berkas kategori BAI
// sehingga tetap tampil dan dapat diunduh seperti sebelumnya. Nomor BAP
// diterbitkan sistem saat simpan; pratinjau memakai placeholder.

const (
	maxMinutesShortRunes = 200
	maxMinutesLongRunes  = 5000
	maxMinutesPeople     = 10
	maxMinutesIncidents  = 50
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

// MinutesIncident adalah satu kejadian pada berita acara dengan bentuk yang
// sama seperti form pelaporan: tanggal mulai, tanggal akhir opsional (rentang),
// waktu/jam opsional, lokasi, dan uraian. Baris Tanggal/Lokasi/Waktu Kejadian
// dan tabel Rincian Kejadian pada PDF diturunkan dari daftar ini saat render.
type MinutesIncident struct {
	DateStart   string `json:"date_start"`
	DateEnd     string `json:"date_end"`
	Time        string `json:"time"`
	Location    string `json:"location"`
	Description string `json:"description"`
}

// MinutesInput adalah isi berita acara. GET draft mengembalikannya terisi
// dari data kasus; POST preview dan POST simpan menerimanya kembali setelah
// diubah Satgas.
type MinutesInput struct {
	Subject string `json:"subject"`

	Reporter MinutesPerson   `json:"reporter"`
	Accused  []MinutesPerson `json:"accused"`
	Victims  []MinutesPerson `json:"victims"`

	Incidents     []MinutesIncident `json:"incidents"`
	ViolenceTypes string            `json:"violence_types"`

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
	LetterNumber string    `json:"letter_number"`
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
	if saved.Incidents == nil {
		// Isian tersimpan dari format lama (sebelum kejadian terstruktur);
		// abaikan agar draf disusun ulang dari data kasus.
		return MinutesInput{}, false, nil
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
	pdf, err := letter.RenderBAP(clean.toBAP(caseNumber, numbering.Placeholder))
	if err != nil {
		return nil, "", fmt.Errorf("review: render berita acara: %w", err)
	}
	return pdf, letter.BAPFileName(caseNumber), nil
}

// SaveMinutes merender berita acara bernomor, menyimpannya sebagai berkas BAI,
// dan mencatat nomornya di registry bap_letters. Nomor diterbitkan sistem di
// dalam transaksi yang sama dengan penyimpanan sehingga kegagalan simpan tidak
// membakar nomor; setiap simpan berita acara mendapat nomor baru.
func (s *Service) SaveMinutes(ctx context.Context, actor Actor, reportID int64, input MinutesInput, ip string) (MinutesResult, error) {
	access, err := s.requireMinutesWriter(ctx, actor, reportID)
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
	caseNumber := strings.TrimSpace(access.caseNumber)

	var (
		result  MinutesResult
		cleanup func()
	)
	err = db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		current, err := s.requireAssignee(ctx, tx, reportID, actor.UserID)
		if err != nil {
			return err
		}
		if !caseEvidenceWritable(current.status) {
			return httpx.ErrConflict("Berita acara tidak dapat dibuat pada tahap kasus ini.")
		}
		number, err := numbering.Next(ctx, tx, numbering.KindMinutes, s.now())
		if err != nil {
			return err
		}
		pdf, err := letter.RenderBAP(clean.toBAP(caseNumber, number))
		if err != nil {
			return fmt.Errorf("review: render berita acara: %w", err)
		}
		stored, storedCleanup, err := s.evidence.StoreGenerated(ctx, letter.BAPFileName(caseNumber), "application/pdf", ".pdf", pdf)
		if err != nil {
			return err
		}
		cleanup = storedCleanup
		if err := s.evidence.SaveMetadata(ctx, tx, reportID, evidence.CategoryBAI, stored, &actor.UserID); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx,
			`SELECT id, uploaded_at FROM evidences WHERE stored_name = $1`,
			stored[0].StoredName).Scan(&result.EvidenceID, &result.CreatedAt); err != nil {
			return fmt.Errorf("review: baca berita acara tersimpan: %w", err)
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO bap_letters (report_id, evidence_id, letter_number, issued_by, issued_at)
			VALUES ($1, $2, $3, $4, now())`,
			reportID, result.EvidenceID, number, actor.UserID); err != nil {
			return fmt.Errorf("review: catat nomor berita acara: %w", err)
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
		result.LetterNumber = number
		result.OriginalName = stored[0].OriginalName
		result.SizeBytes = stored[0].SizeBytes
		return s.audit.Log(ctx, tx, audit.Event{
			ActorType: audit.ActorUser,
			UserID:    &actor.UserID,
			Action:    audit.ActionMinutesGenerated,
			Entity:    "report",
			EntityID:  &reportID,
			IP:        ip,
			Detail: map[string]any{
				"evidence_id":   result.EvidenceID,
				"size_bytes":    len(pdf),
				"letter_number": number,
			},
		})
	})
	if err != nil {
		if cleanup != nil {
			cleanup()
		}
		return MinutesResult{}, err
	}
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

	// Kejadian mengikuti aturan form pelaporan: minimal satu kejadian;
	// tanggal mulai, lokasi, dan uraian wajib; tanggal akhir (untuk rentang)
	// dan waktu/jam opsional. Tanggal memakai WIB dan tidak boleh di masa depan.
	short("violence_types", &in.ViolenceTypes)
	today := startOfDay(time.Now())
	if len(in.Incidents) == 0 {
		fields["incidents"] = "Minimal satu kejadian."
	} else if len(in.Incidents) > maxMinutesIncidents {
		fields["incidents"] = fmt.Sprintf("Maksimal %d kejadian.", maxMinutesIncidents)
	}
	incidents := make([]MinutesIncident, 0, len(in.Incidents))
	for i, raw := range in.Incidents {
		prefix := fmt.Sprintf("incidents.%d", i)
		inc := MinutesIncident{
			DateStart:   strings.TrimSpace(raw.DateStart),
			DateEnd:     strings.TrimSpace(raw.DateEnd),
			Time:        strings.TrimSpace(raw.Time),
			Location:    strings.TrimSpace(raw.Location),
			Description: strings.TrimSpace(strings.ReplaceAll(raw.Description, "\r\n", "\n")),
		}
		start, startErr := time.ParseInLocation(dateLayout, inc.DateStart, deadline.Jakarta)
		switch {
		case startErr != nil:
			fields[prefix+".date_start"] = "Tanggal kejadian tidak valid (YYYY-MM-DD)."
		case start.After(today):
			fields[prefix+".date_start"] = "Tanggal kejadian tidak boleh di masa depan."
		}
		if inc.DateEnd != "" {
			end, endErr := time.ParseInLocation(dateLayout, inc.DateEnd, deadline.Jakarta)
			switch {
			case endErr != nil:
				fields[prefix+".date_end"] = "Tanggal akhir tidak valid (YYYY-MM-DD)."
			case startErr == nil && end.Before(start):
				fields[prefix+".date_end"] = "Tanggal akhir tidak boleh sebelum tanggal mulai."
			case end.After(today):
				fields[prefix+".date_end"] = "Tanggal akhir tidak boleh di masa depan."
			}
		}
		if inc.Time != "" {
			check(prefix+".time", inc.Time, maxMinutesShortRunes, false)
		}
		if inc.Location == "" {
			fields[prefix+".location"] = required
		} else {
			check(prefix+".location", inc.Location, maxMinutesShortRunes, false)
		}
		if inc.Description == "" {
			fields[prefix+".description"] = required
		} else {
			check(prefix+".description", inc.Description, maxMinutesLongRunes, true)
		}
		incidents = append(incidents, inc)
	}
	in.Incidents = incidents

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

func (in MinutesInput) toBAP(caseNumber, number string) letter.BAPData {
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
	// Baris Tanggal/Lokasi/Waktu Kejadian dan tabel Rincian Kejadian pada PDF
	// diturunkan dari daftar kejadian (sumber tunggal, sama seperti form
	// pelaporan).
	dates := make([]string, len(in.Incidents))
	locations := make([]string, len(in.Incidents))
	times := make([]string, len(in.Incidents))
	chronology := make([]letter.BAPChronology, len(in.Incidents))
	anyTime := false
	for i, inc := range in.Incidents {
		when := incidentDateLabel(inc.DateStart, inc.DateEnd)
		dates[i] = when
		locations[i] = inc.Location
		times[i] = inc.Time
		if inc.Time != "" {
			anyTime = true
		}
		rowTime := when
		if inc.Time != "" {
			rowTime += ", " + inc.Time
		}
		chronology[i] = letter.BAPChronology{Time: rowTime, Description: inc.Description}
	}
	incidentTime := "-"
	if anyTime {
		incidentTime = numberedList(times)
	}
	return letter.BAPData{
		CaseNumber:        caseNumber,
		Number:            number,
		Subject:           in.Subject,
		Reporter:          person(in.Reporter),
		Accused:           people(in.Accused),
		Victims:           people(in.Victims),
		IncidentDate:      numberedList(dates),
		IncidentLocation:  numberedList(locations),
		IncidentTime:      incidentTime,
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

// incidentDateLabel memformat tanggal kejadian seperti pada template, mis.
// "2 Desember 2026" atau rentang "2 – 5 Desember 2026".
func incidentDateLabel(startRaw, endRaw string) string {
	start, err := time.ParseInLocation(dateLayout, startRaw, deadline.Jakarta)
	if err != nil {
		return startRaw
	}
	label := formatDay(start)
	if endRaw == "" {
		return label
	}
	end, err := time.ParseInLocation(dateLayout, endRaw, deadline.Jakarta)
	if err != nil || end.Equal(start) {
		return label
	}
	return label + " – " + formatDay(end)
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

	// Kejadian: diteruskan terstruktur agar form sama dengan form pelaporan;
	// ringkasan tanggal/lokasi/waktu dan tabel rincian PDF diturunkan darinya
	// saat render.
	rows, err = s.pool.Query(ctx, `
		SELECT date_start, date_end, location, description, COALESCE(time_info, '')
		FROM incidents WHERE report_id = $1
		ORDER BY date_start, id`, reportID)
	if err != nil {
		return MinutesInput{}, fmt.Errorf("review: baca kejadian untuk berita acara: %w", err)
	}
	draft.Incidents = []MinutesIncident{}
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
		inc := MinutesIncident{
			DateStart:   start.Format(dateLayout),
			Time:        strings.TrimSpace(timeInfo),
			Location:    strings.TrimSpace(location),
			Description: strings.TrimSpace(description),
		}
		if end != nil && !end.Equal(start) {
			inc.DateEnd = end.Format(dateLayout)
		}
		draft.Incidents = append(draft.Incidents, inc)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return MinutesInput{}, fmt.Errorf("review: iterasi kejadian berita acara: %w", err)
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

	// Penyusun berita acara = PJ; "Mengetahui" = Ketua Satgas pada surat tugas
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

	// Perihal ringkas dan konsisten; rincian jenis kekerasan sudah tercantum
	// pada Bagian 4 "Jenis Kekerasan yang Dilakukan".
	caseNumber = strings.TrimSpace(caseNumber)
	draft.Subject = "Pengaduan dugaan kekerasan (kasus " + caseNumber + ")"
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
