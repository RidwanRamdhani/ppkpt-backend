package report

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"mime/multipart"
	"strings"
	"time"

	"github.com/RidwanRamdhani/ppkpt-backend/internal/audit"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/evidence"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/notification"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/platform/db"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/platform/httpx"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/workflow"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

const (
	// maxTicketAttempts membatasi pengulangan saat kode tiket kebetulan sudah
	// dipakai laporan lain (peluangnya sangat kecil).
	maxTicketAttempts = 5
)

// errTicketCollision menandai bentrok case_number sehingga transaksi
// diulang dengan tiket baru.
var errTicketCollision = errors.New("report: kode tiket bentrok")

// Options mengatur perilaku layanan pelaporan.
type Options struct {
	BcryptCost     int // biaya bcrypt untuk hash PIN; default 12
	PinMaxAttempts int // percobaan PIN sebelum dikunci; default 5
	PinLockMinutes int // lama kunci PIN; default 15
	ReviewDueDays  int // tenggat penelaahan untuk state machine
	ExamDueDays    int // tenggat pemeriksaan untuk state machine
	// DupeWindowHours adalah jendela waktu (jam) untuk menandai laporan baru
	// sebagai kemungkinan duplikat dari laporan ber-fingerprint sama; default 72.
	DupeWindowHours int
}

// Result adalah respons 201 berisi tiket dan PIN. PIN hanya diberikan sekali.
type Result struct {
	CaseNumber string `json:"case_number"`
	PIN        string `json:"pin"`
}

// Service mengelola pengiriman laporan portal, cek status, dan pelengkapan.
type Service struct {
	pool            *pgxpool.Pool
	evidence        *evidence.Service
	auditor         *audit.Service
	notifier        *notification.Service
	logger          *slog.Logger
	flow            *workflow.Service
	bcryptCost      int
	pinMaxAttempts  int
	pinLockMinutes  int
	dupeWindowHours int
	dummyPinHash    []byte
	now             func() time.Time
}

const (
	defaultPinMaxAttempts  = 5
	defaultPinLockMinutes  = 15
	defaultDupeWindowHours = 72
)

// NewService membuat layanan pelaporan. auditor/notifier/logger boleh nil agar
// mudah diuji; evidence wajib karena seluruh laporan portal menyertakan bukti.
func NewService(
	pool *pgxpool.Pool,
	evidenceSvc *evidence.Service,
	auditor *audit.Service,
	notifier *notification.Service,
	logger *slog.Logger,
	opts Options,
) *Service {
	if auditor == nil {
		auditor = audit.NewService()
	}
	if logger == nil {
		logger = slog.Default()
	}
	cost := opts.BcryptCost
	if cost < bcrypt.MinCost || cost > bcrypt.MaxCost {
		cost = bcrypt.DefaultCost
	}
	if opts.PinMaxAttempts <= 0 {
		opts.PinMaxAttempts = defaultPinMaxAttempts
	}
	if opts.PinLockMinutes <= 0 {
		opts.PinLockMinutes = defaultPinLockMinutes
	}
	if opts.DupeWindowHours <= 0 {
		opts.DupeWindowHours = defaultDupeWindowHours
	}

	// Hash dummy membuat waktu respons tiket tidak dikenal setara dengan PIN
	// salah pada tiket yang ada.
	dummy, err := bcrypt.GenerateFromPassword([]byte("dummy-pin-timing"), cost)
	if err != nil {
		logger.Error("gagal membuat hash dummy PIN", "err", err)
	}

	return &Service{
		pool:            pool,
		evidence:        evidenceSvc,
		auditor:         auditor,
		notifier:        notifier,
		logger:          logger,
		flow:            workflow.NewService(auditor, workflow.Options{ReviewDueDays: opts.ReviewDueDays, ExamDueDays: opts.ExamDueDays}),
		bcryptCost:      cost,
		pinMaxAttempts:  opts.PinMaxAttempts,
		pinLockMinutes:  opts.PinLockMinutes,
		dupeWindowHours: opts.DupeWindowHours,
		dummyPinHash:    dummy,
		now:             time.Now,
	}
}

// Submit memvalidasi payload, menyimpan berkas bukti, lalu menulis seluruh data
// laporan dalam satu transaksi.
//
// Urutan penting (NFR-21): validasi dulu, unggah objek, transaksi database, dan
// bila transaksi gagal objek yang sudah terunggah dihapus. Email bukti
// pelaporan dikirim setelah commit; kegagalannya tidak memengaruhi respons.
func (s *Service) Submit(ctx context.Context, req SubmitRequest, files []*multipart.FileHeader, ip string) (Result, error) {
	sub, appErr := req.Validate(s.now())
	if appErr != nil {
		return Result{}, appErr
	}
	// Fingerprint isi laporan dihitung sekali; dipakai untuk menandai
	// kemungkinan duplikat tanpa memindai seluruh tabel (lihat insert).
	fingerprint := Fingerprint(sub)

	validated, err := s.evidence.Validate(ctx, files)
	if err != nil {
		var malware *evidence.MalwareError
		if errors.As(err, &malware) {
			if auditErr := s.auditor.Log(ctx, s.pool, audit.Event{
				ActorType: audit.ActorReporter,
				Action:    audit.ActionEvidenceRejected,
				Entity:    "evidence",
				IP:        ip,
				Detail: map[string]any{
					"file":      malware.FileName,
					"signature": malware.Signature,
					"engine":    "clamav",
					"context":   "report_submit",
				},
			}); auditErr != nil {
				s.logger.Error("report: gagal mencatat audit penolakan berkas", "err", auditErr)
			}
			return Result{}, evidence.ErrMalwareRejected()
		}
		return Result{}, err
	}
	// R10: bukti wajib minimal satu total — unggah berkas ATAU tautan (mis.
	// video di YouTube/Drive yang terlalu besar untuk diunggah).
	if len(validated) == 0 && len(sub.EvidenceLinks) == 0 {
		appErr = httpx.ErrValidation("Minimal satu bukti wajib dilampirkan (unggah berkas atau tautan video).")
		appErr.Fields = map[string]string{"evidences": appErr.Message}
		return Result{}, appErr
	}

	// Siapkan tiket, PIN, dan hash sebelum mengunggah agar kegagalan acak/hash
	// tidak meninggalkan objek di bucket.
	ticket, pin, pinHash, err := s.newCredentials()
	if err != nil {
		return Result{}, err
	}

	stored, cleanup, err := s.evidence.StoreFiles(ctx, validated)
	if err != nil {
		return Result{}, err
	}

	var reportID int64
	for attempt := 0; attempt < maxTicketAttempts; attempt++ {
		if attempt > 0 {
			if ticket, err = GenerateTicket(); err != nil {
				cleanup()
				return Result{}, err
			}
		}
		reportID, err = s.insert(ctx, sub, fingerprint, ticket, pinHash, stored, ip)
		if errors.Is(err, errTicketCollision) {
			continue
		}
		break
	}
	if err != nil {
		cleanup()
		if errors.Is(err, errTicketCollision) {
			// Praktis tidak mungkin terjadi; jangan bocorkan detail ke klien.
			s.logger.Error("kode tiket terus bentrok", "attempts", maxTicketAttempts)
			return Result{}, httpx.ErrInternal()
		}
		return Result{}, err
	}

	if s.notifier != nil {
		s.notifier.SendReportReceipt(sub.Reporter.Email, ticket, pin)
	}

	s.logger.Info("laporan diterima", "report_id", reportID)
	return Result{CaseNumber: ticket, PIN: pin}, nil
}

// newCredentials membuat tiket, PIN, dan hash PIN sekali per pengiriman.
func (s *Service) newCredentials() (ticket, pin, pinHash string, err error) {
	if ticket, err = GenerateTicket(); err != nil {
		return "", "", "", err
	}
	if pin, err = GeneratePIN(); err != nil {
		return "", "", "", err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(pin), s.bcryptCost)
	if err != nil {
		return "", "", "", fmt.Errorf("report: hash PIN: %w", err)
	}
	return ticket, pin, string(hash), nil
}

// insert menulis laporan lengkap dalam satu transaksi. Mengembalikan
// errTicketCollision bila case_number sudah dipakai.
//
// Sebelum menulis, laporan diperiksa terhadap laporan lain ber-fingerprint
// sama dalam jendela waktu duplikasi (point lookup lewat
// idx_reports_fingerprint, bukan pemindaian tabel). Bila ada, id laporan asal
// disimpan di possible_duplicate_of untuk ditelaah PJ; laporan tetap disimpan
// dan pelapor tetap menerima tiket baru.
func (s *Service) insert(ctx context.Context, sub Submission, fingerprint, caseNumber, pinHash string, stored []evidence.Stored, ip string) (int64, error) {
	var reportID int64
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		// Serialisasi resubmit identik yang nyaris bersamaan (mis. dobel-klik)
		// tanpa mengunci laporan ber-fingerprint lain.
		if _, err := tx.Exec(ctx,
			`SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, fingerprint); err != nil {
			return fmt.Errorf("report: kunci deduplikasi: %w", err)
		}

		var dupID *int64
		var dup int64
		dupErr := tx.QueryRow(ctx, `
			SELECT id FROM reports
			WHERE content_fingerprint = $1
			  AND created_at >= now() - make_interval(hours => $2)
			ORDER BY created_at DESC
			LIMIT 1`, fingerprint, s.dupeWindowHours).Scan(&dup)
		switch {
		case dupErr == nil:
			dupID = &dup
		case errors.Is(dupErr, pgx.ErrNoRows):
			// tidak ada duplikat dalam jendela waktu
		default:
			return fmt.Errorf("report: cek duplikat: %w", dupErr)
		}

		id, err := insertReport(ctx, tx, sub, caseNumber, pinHash, fingerprint, dupID)
		if err != nil {
			return err
		}
		reportID = id

		if err := insertReporter(ctx, tx, id, sub.Reporter); err != nil {
			return err
		}
		if err := insertParties(ctx, tx, id, sub); err != nil {
			return err
		}
		for _, inc := range sub.Incidents {
			if err := insertIncident(ctx, tx, id, inc); err != nil {
				return err
			}
		}
		if err := insertViolationTypes(ctx, tx, id, sub.ViolationTypes); err != nil {
			return err
		}
		if err := insertEvidenceLinks(ctx, tx, id, sub.EvidenceLinks); err != nil {
			return err
		}
		if err := insertWitnesses(ctx, tx, id, sub.Witnesses); err != nil {
			return err
		}
		if err := s.evidence.SaveMetadata(ctx, tx, id, evidence.CategoryBukti, stored, nil); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO status_history (report_id, from_status, to_status, changed_by)
			VALUES ($1, NULL, 'DILAPORKAN', NULL)`, id); err != nil {
			return fmt.Errorf("report: catat status awal: %w", err)
		}

		return s.auditor.Log(ctx, tx, audit.Event{
			ActorType: audit.ActorReporter,
			Action:    audit.ActionReportSubmitted,
			Entity:    "report",
			EntityID:  &id,
			IP:        ip,
			Detail: map[string]any{
				"channel":         "PORTAL",
				"violation_types": sub.ViolationTypes,
				// Hanya jumlah: identitas saksi tidak boleh masuk audit (data
				// sensitif, #18).
				"incidents":      len(sub.Incidents),
				"evidence_links": len(sub.EvidenceLinks),
				"witnesses":      len(sub.Witnesses),
				// Hanya penanda boolean; tidak membocorkan isi laporan atau
				// laporan asal ke log audit.
				"possible_duplicate": dupID != nil,
			},
		})
	})
	if err != nil {
		return 0, err
	}
	return reportID, nil
}

const insertReportSQL = `
	INSERT INTO reports
		(case_number, pin_hash, channel, status, reporter_is_victim,
		 additional_description, reported_elsewhere, reported_to,
		 expectation, consent_at, consent_text_version,
		 content_fingerprint, possible_duplicate_of)
	VALUES ($1, $2, 'PORTAL', 'DILAPORKAN', $3, $4, $5, $6, $7, now(), $8, $9, $10)
	ON CONFLICT (case_number) DO NOTHING
	RETURNING id`

func insertReport(ctx context.Context, tx pgx.Tx, sub Submission, caseNumber, pinHash, fingerprint string, possibleDuplicateOf *int64) (int64, error) {
	var id int64
	err := tx.QueryRow(ctx, insertReportSQL,
		caseNumber,
		pinHash,
		sub.ReporterIsVictim,
		nullIfEmpty(sub.AdditionalDescription),
		sub.ReportedElsewhere,
		nullIfEmpty(sub.ReportedTo),
		nullIfEmpty(sub.Expectation),
		sub.ConsentTextVersion,
		fingerprint,
		possibleDuplicateOf,
	).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, errTicketCollision
	}
	if err != nil {
		return 0, fmt.Errorf("report: simpan laporan: %w", err)
	}
	return id, nil
}

func insertReporter(ctx context.Context, tx pgx.Tx, reportID int64, r ReporterInput) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO reporters
			(report_id, name, age, gender, id_number, category, institution, faculty, program, phone, email,
			 birth_info, relation_to_victim)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
		reportID,
		r.Name,
		r.Age,
		nullIfEmpty(r.Gender),
		nullIfEmpty(r.IDNumber),
		nullIfEmpty(r.Category),
		nullIfEmpty(r.Institution),
		nullIfEmpty(r.Faculty),
		nullIfEmpty(r.Program),
		nullIfEmpty(r.Phone),
		nullIfEmpty(r.Email),
		nullIfEmpty(r.BirthInfo),
		nullIfEmpty(r.RelationToVictim),
	)
	if err != nil {
		return fmt.Errorf("report: simpan pelapor: %w", err)
	}
	return nil
}

// insertParties menulis korban dan seluruh terlapor. Bila pelapor adalah
// korban, satu baris KORBAN disalin dari data pelapor agar dapat dipakai pada
// session_participants (Phase 8).
func insertParties(ctx context.Context, tx pgx.Tx, reportID int64, sub Submission) error {
	victim := partyFromReporter(sub.Reporter)
	if !sub.ReporterIsVictim && sub.Victim != nil {
		victim = *sub.Victim
	}
	if err := insertParty(ctx, tx, reportID, "KORBAN", victim); err != nil {
		return err
	}
	for _, accused := range sub.Accused {
		if err := insertParty(ctx, tx, reportID, "TERLAPOR", accused); err != nil {
			return err
		}
	}
	return nil
}

func partyFromReporter(r ReporterInput) PersonInput {
	return PersonInput{
		Name:        r.Name,
		Gender:      r.Gender,
		Category:    r.Category,
		IDNumber:    r.IDNumber,
		Institution: r.Institution,
		Faculty:     r.Faculty,
		Program:     r.Program,
		Contact:     r.Phone,
		BirthInfo:   r.BirthInfo,
	}
}

func insertParty(ctx context.Context, tx pgx.Tx, reportID int64, partyType string, p PersonInput) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO parties
			(report_id, party_type, name, gender, id_number, category, institution, faculty, program, contact, relation_to_other,
			 birth_info)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`,
		reportID,
		partyType,
		p.Name,
		nullIfEmpty(p.Gender),
		nullIfEmpty(p.IDNumber),
		nullIfEmpty(p.Category),
		nullIfEmpty(p.Institution),
		nullIfEmpty(p.Faculty),
		nullIfEmpty(p.Program),
		nullIfEmpty(p.Contact),
		nullIfEmpty(p.RelationToOther),
		nullIfEmpty(p.BirthInfo),
	)
	if err != nil {
		return fmt.Errorf("report: simpan pihak %s: %w", partyType, err)
	}
	return nil
}

func insertIncident(ctx context.Context, tx pgx.Tx, reportID int64, inc Incident) error {
	var dateEnd any
	if inc.DateEnd != nil {
		dateEnd = *inc.DateEnd
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO incidents (report_id, date_start, date_end, description, location, time_info)
		VALUES ($1, $2, $3, $4, $5, $6)`,
		reportID, inc.DateStart, dateEnd, inc.Description, inc.Location, nullIfEmpty(inc.TimeInfo))
	if err != nil {
		return fmt.Errorf("report: simpan kejadian: %w", err)
	}
	return nil
}

func insertViolationTypes(ctx context.Context, tx pgx.Tx, reportID int64, codes []string) error {
	for _, code := range codes {
		tag, err := tx.Exec(ctx, `
			INSERT INTO report_violations (report_id, violation_id)
			SELECT $1, id FROM ppkpt_master.violations WHERE id = $2`, reportID, code)
		if err != nil {
			return fmt.Errorf("report: simpan jenis dugaan: %w", err)
		}
		if tag.RowsAffected() == 0 {
			appErr := httpx.ErrValidation("Jenis dugaan kekerasan tidak dikenal.")
			appErr.Fields = map[string]string{"violation_types": appErr.Message}
			return appErr
		}
	}
	return nil
}

func insertEvidenceLinks(ctx context.Context, tx pgx.Tx, reportID int64, links []EvidenceLink) error {
	for _, link := range links {
		_, err := tx.Exec(ctx, `
			INSERT INTO report_evidence_links (report_id, url, note)
			VALUES ($1, $2, $3)`,
			reportID, link.URL, nullIfEmpty(link.Note))
		if err != nil {
			return fmt.Errorf("report: simpan tautan bukti: %w", err)
		}
	}
	return nil
}

func insertWitnesses(ctx context.Context, tx pgx.Tx, reportID int64, witnesses []Witness) error {
	for _, witness := range witnesses {
		_, err := tx.Exec(ctx, `
			INSERT INTO report_witnesses (report_id, name, contact, involvement, note)
			VALUES ($1, $2, $3, $4, $5)`,
			reportID, witness.Name,
			nullIfEmpty(witness.Contact),
			nullIfEmpty(witness.Involvement),
			nullIfEmpty(witness.Note))
		if err != nil {
			return fmt.Errorf("report: simpan saksi: %w", err)
		}
	}
	return nil
}

// Status mengembalikan proyeksi status yang aman untuk pelapor. Catatan
// verifikasi hanya diambil untuk status PERLU_DILENGKAPI (FR-14).
func (s *Service) Status(ctx context.Context, r Report, ip string) (StatusView, error) {
	var note string
	if r.Status == workflow.PerluDilengkapi {
		err := s.pool.QueryRow(ctx, `
			SELECT COALESCE(note_for_reporter, '')
			FROM verifications
			WHERE report_id = $1
			ORDER BY created_at DESC, id DESC
			LIMIT 1`, r.ID).Scan(&note)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return StatusView{}, fmt.Errorf("report: baca catatan verifikasi: %w", err)
		}
	}

	visited, err := s.loadVisitedStatuses(ctx, r.ID)
	if err != nil {
		return StatusView{}, err
	}
	progress := workflow.BuildProgress(r.Status, visited, verificationRecorded(visited))

	view := PresentStatus(r, note, s.now(), progress)

	// Audit cek status bersifat best-effort: kegagalan audit tidak boleh
	// menghalangi pelapor melihat status laporannya.
	event := audit.Event{
		ActorType: audit.ActorReporter,
		Action:    audit.ActionStatusChecked,
		Entity:    "report",
		EntityID:  &r.ID,
		IP:        ip,
	}
	if err := s.auditor.Log(ctx, s.pool, event); err != nil {
		s.logger.Warn("gagal mencatat audit cek status", "report_id", r.ID, "err", err)
	}
	return view, nil
}

// loadVisitedStatuses mengumpulkan status yang pernah dilalui kasus dari
// status_history. Dipakai untuk menandai tahap yang selesai/terlewat pada
// progress bar (revisi #22).
func (s *Service) loadVisitedStatuses(ctx context.Context, reportID int64) (map[workflow.Status]bool, error) {
	rows, err := s.pool.Query(ctx,
		`SELECT DISTINCT to_status FROM status_history WHERE report_id = $1`, reportID)
	if err != nil {
		return nil, fmt.Errorf("report: baca riwayat status: %w", err)
	}
	defer rows.Close()

	visited := make(map[workflow.Status]bool, 6)
	for rows.Next() {
		var status string
		if err := rows.Scan(&status); err != nil {
			return nil, fmt.Errorf("report: baca riwayat status: %w", err)
		}
		visited[workflow.Status(status)] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("report: iterasi riwayat status: %w", err)
	}
	return visited, nil
}

// verificationRecorded menurunkan status verifikasi dari riwayat: transisi ke
// PENELAAHAN (dan tahap sesudahnya) hanya mungkin terjadi setelah verifikasi
// dicatat.
func verificationRecorded(visited map[workflow.Status]bool) bool {
	for _, status := range []workflow.Status{
		workflow.Penelaahan, workflow.Pemeriksaan, workflow.Rekomendasi,
		workflow.Keputusan, workflow.Pemantauan, workflow.Selesai,
	} {
		if visited[status] {
			return true
		}
	}
	return false
}

const appendDescriptionSQL = `
	UPDATE reports
	SET additional_description = CASE
	      WHEN additional_description IS NULL OR additional_description = '' THEN $2
	      ELSE additional_description || E'\n\n' || $2
	    END,
	    updated_at = now()
	WHERE id = $1 AND status = $3`

// Complete menyimpan tambahan dari pelapor (teks dan/atau berkas) lalu
// mengembalikan status ke DILAPORKAN (FR-15).
//
// Hanya berlaku saat status PERLU_DILENGKAPI; status lain ditolak 409. Objek
// yang terlanjur diunggah dihapus bila transaksi gagal (NFR-21).
func (s *Service) Complete(ctx context.Context, r Report, additionalText string, files []*multipart.FileHeader, ip string) (Completion, error) {
	if err := workflow.EnsureWritable(r.Status); err != nil {
		return Completion{}, err
	}
	if r.Status != workflow.PerluDilengkapi {
		return Completion{}, httpx.ErrConflict("Laporan tidak sedang menunggu pelengkapan.")
	}

	additionalText = strings.TrimSpace(additionalText)
	if additionalText == "" && len(files) == 0 {
		appErr := httpx.ErrValidation("Tulis tambahan atau lampirkan berkas terlebih dahulu.")
		appErr.Fields = map[string]string{"additional_text": appErr.Message}
		return Completion{}, appErr
	}

	validated, err := s.evidence.Validate(ctx, files)
	if err != nil {
		var malware *evidence.MalwareError
		if errors.As(err, &malware) {
			if auditErr := s.auditor.Log(ctx, s.pool, audit.Event{
				ActorType: audit.ActorReporter,
				Action:    audit.ActionEvidenceRejected,
				Entity:    "report",
				EntityID:  &r.ID,
				IP:        ip,
				Detail: map[string]any{
					"file":      malware.FileName,
					"signature": malware.Signature,
					"engine":    "clamav",
					"context":   "report_complete",
				},
			}); auditErr != nil {
				s.logger.Error("report: gagal mencatat audit penolakan berkas", "err", auditErr)
			}
			return Completion{}, evidence.ErrMalwareRejected()
		}
		return Completion{}, err
	}

	var stored []evidence.Stored
	cleanup := func() {}
	if len(validated) > 0 {
		stored, cleanup, err = s.evidence.StoreFiles(ctx, validated)
		if err != nil {
			return Completion{}, err
		}
	}

	marker := ""
	if additionalText != "" {
		marker = fmt.Sprintf("[%s WIB] %s",
			s.now().In(jakartaZone).Format("2006-01-02 15:04"), additionalText)
	}

	err = db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		if marker != "" {
			tag, err := tx.Exec(ctx, appendDescriptionSQL, r.ID, marker, string(workflow.PerluDilengkapi))
			if err != nil {
				return fmt.Errorf("report: simpan tambahan: %w", err)
			}
			if tag.RowsAffected() == 0 {
				return httpx.ErrConflict("Status laporan sudah berubah. Muat ulang data lalu coba lagi.")
			}
		}

		if len(stored) > 0 {
			if err := s.evidence.SaveMetadata(ctx, tx, r.ID, evidence.CategoryBukti, stored, nil); err != nil {
				return err
			}
		}

		if err := s.flow.Transition(ctx, tx, r.ID, workflow.PerluDilengkapi, workflow.Dilaporkan, nil); err != nil {
			return err
		}

		return s.auditor.Log(ctx, tx, audit.Event{
			ActorType: audit.ActorReporter,
			Action:    audit.ActionReportCompleted,
			Entity:    "report",
			EntityID:  &r.ID,
			IP:        ip,
			Detail:    map[string]any{"files_added": len(stored)},
		})
	})
	if err != nil {
		cleanup()
		return Completion{}, err
	}

	// Email dikirim setelah commit: bila transaksi gagal, pelapor tidak
	// menerima notifikasi palsu (FR-16).
	s.notifyStatusChanged(r)

	return Completion{CaseNumber: r.CaseNumber, Status: string(workflow.Dilaporkan)}, nil
}

// notifyStatusChanged memberi tahu pelapor bahwa status laporan berubah.
// Isi email hanya mengarahkan ke halaman cek status, tanpa status atau detail
// kasus (FR-16, NFR-22). Reporter tanpa email dilewati oleh notification.Service.
func (s *Service) notifyStatusChanged(r Report) {
	if s.notifier == nil {
		return
	}
	s.notifier.SendStatusUpdate(r.ReporterEmail, r.CaseNumber)
}

// nullIfEmpty mengubah string kosong menjadi NULL agar kolom opsional tidak
// menyimpan nilai kosong yang tidak bermakna.
func nullIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
