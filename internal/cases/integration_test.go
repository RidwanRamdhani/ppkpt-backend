package cases_test

// Tes integrasi ini membutuhkan PostgreSQL dengan migrasi 0001 terpasang. Isi
// TEST_DATABASE_URL untuk menjalankannya, misalnya:
//
//	TEST_DATABASE_URL=postgres://ppkpt_app:secret@localhost:5432/ppkpt?sslmode=disable go test ./internal/cases
//
// Akun uji (username berawalan "test_cases_") tidak dihapus karena audit_logs
// append-only mereferensikan users. Laporan uji dihapus di akhir tes.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/RidwanRamdhani/ppkpt-backend/internal/audit"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/auth"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/cases"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/deadline"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/platform/httpx"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/report"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

type integrationEnv struct {
	t       *testing.T
	pool    *pgxpool.Pool
	svc     *cases.Service
	prefix  string
	satgasA int64
	satgasB int64
	pejabat int64
}

func newIntegrationEnv(t *testing.T) *integrationEnv {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL tidak diisi; tes integrasi dilewati")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("koneksi: %v", err)
	}
	t.Cleanup(pool.Close)
	if err := pool.Ping(ctx); err != nil {
		t.Fatalf("ping: %v", err)
	}

	prefix := fmt.Sprintf("%06d", time.Now().UnixNano()%1_000_000)
	cleanupReports(t, pool, prefix)
	t.Cleanup(func() { cleanupReports(t, pool, prefix) })

	env := &integrationEnv{
		t:      t,
		pool:   pool,
		prefix: prefix,
		svc: cases.NewService(pool, nil, audit.NewService(), nil,
			slog.New(slog.NewTextHandler(io.Discard, nil)),
			cases.Options{
				WarnReviewDays: 2, WarnExamDays: 7,
				ReviewDueDays: 7, ExamDueDays: 30,
				BcryptCost: bcrypt.MinCost,
			}),
	}
	env.satgasA = env.user(auth.RoleSatgas, "satgas_a")
	env.satgasB = env.user(auth.RoleSatgas, "satgas_b")
	env.pejabat = env.user(auth.RolePejabat, "pejabat")
	return env
}

// cleanupReports menghapus laporan uji beserta rekomendasinya. Tabel
// recommendations tidak memakai ON DELETE CASCADE dari conclusions, sehingga
// barisnya harus dihapus lebih dulu agar DELETE reports tidak gagal.
func cleanupReports(t *testing.T, pool *pgxpool.Pool, prefix string) {
	t.Helper()
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `
		DELETE FROM recommendations
		WHERE conclusion_id IN (
			SELECT c.id FROM conclusions c
			JOIN reports r ON r.id = c.report_id
			WHERE r.case_number LIKE $1
		)`, prefix+"%",
	); err != nil {
		t.Logf("bersihkan rekomendasi uji gagal (abaikan): %v", err)
	}
	if _, err := pool.Exec(ctx, `
		DELETE FROM session_participants
		WHERE session_id IN (
			SELECT es.id FROM examination_sessions es
			JOIN reports r ON r.id = es.report_id
			WHERE r.case_number LIKE $1
		)`, prefix+"%",
	); err != nil {
		t.Logf("bersihkan peserta sesi uji gagal (abaikan): %v", err)
	}
	if _, err := pool.Exec(ctx,
		`DELETE FROM reports WHERE case_number LIKE $1`, prefix+"%",
	); err != nil {
		t.Logf("bersihkan laporan uji gagal (abaikan): %v", err)
	}
}

func (e *integrationEnv) user(role, label string) int64 {
	e.t.Helper()
	username := fmt.Sprintf("test_cases_%s_%s", e.prefix, label)
	var id int64
	err := e.pool.QueryRow(context.Background(), `
		INSERT INTO users (name, username, email, password_hash, role, is_active, must_change_password)
		VALUES ($1, $2, $3, 'x', $4, TRUE, FALSE)
		ON CONFLICT (username) DO UPDATE SET name = EXCLUDED.name
		RETURNING id`,
		"Petugas "+label, username, username+"@test.local", role,
	).Scan(&id)
	if err != nil {
		e.t.Fatalf("buat user %s: %v", label, err)
	}
	return id
}

type reportSeed struct {
	suffix           string
	status           string
	condition        *string
	assigned         *int64
	confidential     bool
	reporterIsVictim *bool
	reporterName     string
	reporterIDNumber string
	violation        string
	reviewDue        *time.Time
	conclusion       bool
	caseTaken        bool
}

func (e *integrationEnv) report(seed reportSeed) int64 {
	e.t.Helper()
	ctx := context.Background()
	caseNumber := e.prefix + seed.suffix
	reporterIsVictim := true
	if seed.reporterIsVictim != nil {
		reporterIsVictim = *seed.reporterIsVictim
	}

	var id int64
	err := e.pool.QueryRow(ctx, `
		INSERT INTO reports
			(case_number, pin_hash, channel, status, case_condition, reporter_is_victim,
			 chronology, assigned_to, received_at, review_due_at, reporter_confidential)
		VALUES ($1, 'x', 'HOTLINE', $2, $3, $7, 'Kronologi uji', $4, now(), $5, $6)
		RETURNING id`,
		caseNumber, seed.status, seed.condition, seed.assigned, seed.reviewDue, seed.confidential, reporterIsVictim,
	).Scan(&id)
	if err != nil {
		e.t.Fatalf("buat laporan %s: %v", caseNumber, err)
	}

	reporterName := seed.reporterName
	if reporterName == "" {
		reporterName = "Pelapor-" + e.prefix
	}
	if _, err := e.pool.Exec(ctx, `
		INSERT INTO reporters (report_id, name, age, gender, category, institution, faculty, program, phone, email, id_number)
		VALUES ($1, $2, 21, 'PEREMPUAN', 'MAHASISWA', 'Telkom University', 'FRI', 'Informatika',
		        '+628123456789', $3, NULLIF($4, ''))`,
		id, reporterName, "pelapor-"+e.prefix+"@test.local", seed.reporterIDNumber,
	); err != nil {
		e.t.Fatalf("buat pelapor: %v", err)
	}

	for i, partyType := range []string{"KORBAN", "TERLAPOR"} {
		if _, err := e.pool.Exec(ctx, `
			INSERT INTO parties (report_id, party_type, name, gender, category, institution)
			VALUES ($1, $2, $3, 'PEREMPUAN', 'MAHASISWA', 'Telkom University')`,
			id, partyType, fmt.Sprintf("%s-%s-%d", partyType, e.prefix, i),
		); err != nil {
			e.t.Fatalf("buat pihak: %v", err)
		}
	}

	if _, err := e.pool.Exec(ctx, `
		INSERT INTO incidents (report_id, date_start, location, description)
		VALUES ($1, CURRENT_DATE - 1, 'Kampus', 'Kejadian uji')`, id,
	); err != nil {
		e.t.Fatalf("buat kejadian: %v", err)
	}

	if _, err := e.pool.Exec(ctx, `
		INSERT INTO report_violations (report_id, violation_id)
		VALUES ($1, $2)`, id, seed.violation,
	); err != nil {
		e.t.Fatalf("buat jenis dugaan: %v", err)
	}

	if _, err := e.pool.Exec(ctx, `
		INSERT INTO evidences
			(report_id, category, original_name, stored_name, mime_type, size_bytes, uploaded_by)
		VALUES ($1, 'BUKTI', 'bukti.pdf', $2, 'application/pdf', 1024, $3)`,
		id, e.prefix+"-"+seed.suffix, e.satgasA,
	); err != nil {
		e.t.Fatalf("buat bukti: %v", err)
	}

	if _, err := e.pool.Exec(ctx, `
		INSERT INTO status_history (report_id, from_status, to_status, changed_by)
		VALUES ($1, NULL, $2, NULL)`, id, seed.status,
	); err != nil {
		e.t.Fatalf("buat riwayat status: %v", err)
	}

	if seed.conclusion {
		if _, err := e.pool.Exec(ctx, `
			INSERT INTO conclusions
				(report_id, result, summary, submission_status, submitted_at, created_by)
			VALUES ($1, 'TERBUKTI', 'Ringkasan kesimpulan uji', 'DIAJUKAN', now(), $2)`,
			id, e.satgasA,
		); err != nil {
			e.t.Fatalf("buat kesimpulan: %v", err)
		}
	}

	if seed.caseTaken {
		if _, err := e.pool.Exec(ctx, `
			INSERT INTO audit_logs (user_id, actor_type, action, entity, entity_id)
			VALUES ($1, 'USER', 'CASE_TAKEN', 'report', $2)`,
			e.satgasA, id,
		); err != nil {
			e.t.Fatalf("buat audit pengambilan: %v", err)
		}
	}

	return id
}

func strPtr(v string) *string { return &v }
func int64Ptr(v int64) *int64 { return &v }
func boolPtr(v bool) *bool    { return &v }

func appErrStatus(t *testing.T, err error, want int) {
	t.Helper()
	var appErr *httpx.AppError
	if !errors.As(err, &appErr) {
		t.Fatalf("error bukan AppError: %v", err)
	}
	if appErr.Status != want {
		t.Fatalf("status AppError = %d, ingin %d", appErr.Status, want)
	}
}

func appErrorOf(t *testing.T, err error) *httpx.AppError {
	t.Helper()
	var appErr *httpx.AppError
	if !errors.As(err, &appErr) {
		t.Fatalf("error bukan AppError: %v", err)
	}
	return appErr
}

func TestIntegrasiInputManual(t *testing.T) {
	e := newIntegrationEnv(t)
	ctx := context.Background()
	now := time.Now()
	age := 30

	req := cases.ManualRequest{
		SubmitRequest: report.SubmitRequest{
			Reporter: report.ReporterInput{
				Name:        "Pelapor Manual " + e.prefix,
				Age:         &age,
				Gender:      "PEREMPUAN",
				Category:    "DOSEN",
				Institution: "Telkom University",
				Phone:       "081234567890",
			},
			ReporterIsVictim: true,
			Accused: []report.PersonInput{{
				Name: "Terlapor Manual " + e.prefix,
			}},
			Incidents: []report.IncidentRequest{{
				DateStart:   now.AddDate(0, 0, -5).Format("2006-01-02"),
				Location:    "Gedung A",
				Description: "Kejadian input manual",
			}},
			ViolationTypes: []string{"PERUNDUNGAN"},
		},
		Channel:      "RUJUKAN",
		ReferralUnit: "Layanan Psikologi",
		ReceivedAt:   now.AddDate(0, 0, -1).Format("2006-01-02"),
		OfficerNote:  "Catatan petugas uji.",
	}

	result, err := e.svc.CreateManual(ctx, cases.Actor{UserID: e.satgasA, Role: auth.RoleSatgas},
		req, nil, "203.0.113.9")
	if err != nil {
		t.Fatalf("CreateManual: %v", err)
	}
	if len(result.CaseNumber) != report.TicketDigits || len(result.PIN) != report.PINDigits {
		t.Fatalf("kredensial tidak valid: %+v", result)
	}

	var (
		id             int64
		channel        string
		status         string
		enteredBy      *int64
		assignedTo     *int64
		receivedAt     *time.Time
		additional     *string
		consentAt      *time.Time
		consentVersion *string
		pinHash        string
		reporterEmail  *string
	)
	err = e.pool.QueryRow(ctx, `
		SELECT r.id, r.channel, r.status, r.entered_by, r.assigned_to,
		       r.received_at, r.additional_description, r.consent_at,
		       r.consent_text_version, r.pin_hash, rp.email
		FROM reports r
		JOIN reporters rp ON rp.report_id = r.id
		WHERE r.case_number = $1`, result.CaseNumber).Scan(
		&id, &channel, &status, &enteredBy, &assignedTo,
		&receivedAt, &additional, &consentAt, &consentVersion, &pinHash, &reporterEmail,
	)
	if err != nil {
		t.Fatalf("baca laporan manual: %v", err)
	}
	t.Cleanup(func() {
		if _, err := e.pool.Exec(context.Background(), `DELETE FROM reports WHERE id = $1`, id); err != nil {
			t.Logf("bersihkan laporan manual gagal (abaikan): %v", err)
		}
	})

	if channel != "RUJUKAN" || status != "DILAPORKAN" {
		t.Errorf("channel/status = %q/%q", channel, status)
	}
	if enteredBy == nil || *enteredBy != e.satgasA {
		t.Errorf("entered_by = %v", enteredBy)
	}
	if assignedTo != nil {
		t.Errorf("assigned_to = %v, ingin NULL (laporan masuk pool belum ditugaskan, R2)", assignedTo)
	}
	if receivedAt == nil || receivedAt.In(deadline.Jakarta).Format("2006-01-02") != req.ReceivedAt {
		t.Errorf("received_at = %v, ingin %s", receivedAt, req.ReceivedAt)
	}
	if additional == nil || !strings.Contains(*additional, "Catatan petugas uji.") ||
		!strings.Contains(*additional, "[Petugas ") {
		t.Errorf("additional_description = %v", additional)
	}
	if consentAt != nil || consentVersion != nil {
		t.Errorf("consent manual seharusnya NULL: %v %v", consentAt, consentVersion)
	}
	if reporterEmail != nil {
		t.Errorf("email pelapor = %v, ingin NULL", reporterEmail)
	}
	if pinHash == result.PIN {
		t.Error("PIN tersimpan plaintext")
	}
	if err := bcrypt.CompareHashAndPassword([]byte(pinHash), []byte(result.PIN)); err != nil {
		t.Errorf("hash PIN tidak cocok: %v", err)
	}

	counts := []struct {
		query string
		want  int
	}{
		{`SELECT count(*) FROM parties WHERE report_id = $1`, 2},
		{`SELECT count(*) FROM incidents WHERE report_id = $1`, 1},
		{`SELECT count(*) FROM report_violations WHERE report_id = $1`, 1},
		{`SELECT count(*) FROM status_history WHERE report_id = $1 AND from_status IS NULL AND to_status = 'DILAPORKAN'`, 1},
		{`SELECT count(*) FROM audit_logs WHERE action = 'CASE_CREATED' AND entity = 'report' AND entity_id = $1`, 1},
	}
	for _, item := range counts {
		var got int
		if err := e.pool.QueryRow(ctx, item.query, id).Scan(&got); err != nil {
			t.Fatalf("hitung %q: %v", item.query, err)
		}
		if got != item.want {
			t.Errorf("%q = %d, ingin %d", item.query, got, item.want)
		}
	}
}

func TestIntegrasiAssignDanRiwayat(t *testing.T) {
	e := newIntegrationEnv(t)
	ctx := context.Background()
	reportID := e.report(reportSeed{suffix: "21", status: "DILAPORKAN", violation: "FISIK"})
	admin := cases.Actor{UserID: e.satgasA, Role: auth.RoleAdmin}
	reviewDueStr, examDueStr := dueDate(7), dueDate(30)

	result, err := e.svc.Assign(ctx, admin, reportID,
		cases.AssignInput{
			UserID: e.satgasB, Note: "beban penelaahan",
			ReviewDueAt: reviewDueStr, ExamDueAt: examDueStr,
		}, "203.0.113.9")
	if err != nil {
		t.Fatalf("Assign: %v", err)
	}
	if result.AssignedTo.ID != e.satgasB {
		t.Errorf("assigned_to = %d, ingin %d", result.AssignedTo.ID, e.satgasB)
	}

	var assignedTo *int64
	var reviewDue, examDue time.Time
	if err := e.pool.QueryRow(ctx,
		`SELECT assigned_to, review_due_at, exam_due_at FROM reports WHERE id = $1`,
		reportID).Scan(&assignedTo, &reviewDue, &examDue); err != nil {
		t.Fatalf("baca PJ: %v", err)
	}
	if assignedTo == nil || *assignedTo != e.satgasB {
		t.Fatalf("assigned_to = %v, ingin %d", assignedTo, e.satgasB)
	}
	if reviewDue.In(deadline.Jakarta).Format("2006-01-02") != reviewDueStr ||
		examDue.In(deadline.Jakarta).Format("2006-01-02") != examDueStr {
		t.Errorf("tenggat = %v/%v, ingin %s/%s", reviewDue, examDue, reviewDueStr, examDueStr)
	}

	var assignedBy int64
	var note string
	if err := e.pool.QueryRow(ctx, `
		SELECT assigned_by, COALESCE(note, '')
		FROM case_assignments WHERE case_id = $1 ORDER BY id DESC LIMIT 1`,
		reportID).Scan(&assignedBy, &note); err != nil {
		t.Fatalf("baca riwayat penugasan: %v", err)
	}
	if assignedBy != e.satgasA || note != "beban penelaahan" {
		t.Errorf("riwayat = by %d note %q", assignedBy, note)
	}

	// Penugasan ulang diizinkan selama kasus belum selesai; tenggat ikut
	// diperbarui sesuai nilai yang dikirim.
	newReview := dueDate(10)
	if _, err := e.svc.Assign(ctx, admin, reportID,
		cases.AssignInput{
			UserID: e.satgasA, ReviewDueAt: newReview, ExamDueAt: dueDate(40),
		}, ""); err != nil {
		t.Fatalf("Assign ulang: %v", err)
	}
	if err := e.pool.QueryRow(ctx,
		`SELECT review_due_at FROM reports WHERE id = $1`, reportID).Scan(&reviewDue); err != nil {
		t.Fatalf("baca tenggat baru: %v", err)
	}
	if reviewDue.In(deadline.Jakarta).Format("2006-01-02") != newReview {
		t.Errorf("tenggat penelaahan baru = %v, ingin %s", reviewDue, newReview)
	}
	var rows int
	if err := e.pool.QueryRow(ctx,
		`SELECT count(*) FROM case_assignments WHERE case_id = $1`, reportID).Scan(&rows); err != nil {
		t.Fatalf("hitung riwayat: %v", err)
	}
	if rows != 2 {
		t.Errorf("riwayat penugasan = %d, ingin 2", rows)
	}

	list, err := e.svc.ListAssignments(ctx, admin, reportID)
	if err != nil {
		t.Fatalf("ListAssignments: %v", err)
	}
	if len(list.Items) != 2 || list.Items[0].AssignedTo.ID != e.satgasA {
		t.Errorf("daftar riwayat tidak sesuai: %+v", list.Items)
	}

	var audits int
	if err := e.pool.QueryRow(ctx, `
		SELECT count(*) FROM audit_logs
		WHERE action = 'CASE_ASSIGNED' AND entity = 'report' AND entity_id = $1`,
		reportID).Scan(&audits); err != nil {
		t.Fatalf("hitung audit: %v", err)
	}
	if audits != 2 {
		t.Errorf("audit CASE_ASSIGNED = %d, ingin 2", audits)
	}

	if err := e.pool.QueryRow(ctx, `
		SELECT count(*) FROM audit_logs
		WHERE action = 'CASE_DEADLINE_SET' AND entity = 'report' AND entity_id = $1`,
		reportID).Scan(&audits); err != nil {
		t.Fatalf("hitung audit tenggat: %v", err)
	}
	if audits != 2 {
		t.Errorf("audit CASE_DEADLINE_SET = %d, ingin 2", audits)
	}
}

func TestIntegrasiAssignValidasi(t *testing.T) {
	e := newIntegrationEnv(t)
	ctx := context.Background()
	admin := cases.Actor{UserID: e.satgasA, Role: auth.RoleAdmin}
	reviewDue, examDue := dueDate(7), dueDate(30)

	closed := e.report(reportSeed{suffix: "32", status: "SELESAI", violation: "FISIK"})
	_, err := e.svc.Assign(ctx, admin, closed, cases.AssignInput{
		UserID: e.satgasB, ReviewDueAt: reviewDue, ExamDueAt: examDue,
	}, "")
	if appErr := appErrorOf(t, err); appErr.Status != 409 {
		t.Fatalf("assign kasus selesai = %d, ingin 409", appErr.Status)
	}

	open := e.report(reportSeed{suffix: "33", status: "DILAPORKAN", violation: "FISIK"})
	_, err = e.svc.Assign(ctx, admin, open, cases.AssignInput{
		UserID: e.pejabat, ReviewDueAt: reviewDue, ExamDueAt: examDue,
	}, "")
	appErr := appErrorOf(t, err)
	if appErr.Status != 422 || appErr.Fields["user_id"] == "" {
		t.Fatalf("assign non-Satgas = %+v, ingin 422 dengan field user_id", appErr)
	}

	// Hanya admin yang boleh menugaskan.
	_, err = e.svc.Assign(ctx, cases.Actor{UserID: e.satgasB, Role: auth.RoleSatgas},
		open, cases.AssignInput{
			UserID: e.satgasB, ReviewDueAt: reviewDue, ExamDueAt: examDue,
		}, "")
	if appErr := appErrorOf(t, err); appErr.Status != 403 {
		t.Fatalf("assign oleh Satgas = %d, ingin 403", appErr.Status)
	}

	// Tenggat wajib diisi untuk kedua tahap.
	_, err = e.svc.Assign(ctx, admin, open, cases.AssignInput{UserID: e.satgasB}, "")
	appErr = appErrorOf(t, err)
	if appErr.Status != 422 || appErr.Fields["review_due_at"] == "" || appErr.Fields["exam_due_at"] == "" {
		t.Fatalf("assign tanpa tenggat = %+v, ingin 422 untuk kedua tenggat", appErr)
	}

	// Tenggat tidak boleh di masa lalu dan formatnya harus YYYY-MM-DD.
	past := time.Now().In(deadline.Jakarta).AddDate(0, 0, -1).Format("2006-01-02")
	_, err = e.svc.Assign(ctx, admin, open, cases.AssignInput{
		UserID: e.satgasB, ReviewDueAt: past, ExamDueAt: examDue,
	}, "")
	appErr = appErrorOf(t, err)
	if appErr.Status != 422 || appErr.Fields["review_due_at"] == "" {
		t.Fatalf("assign tenggat lampau = %+v, ingin 422 review_due_at", appErr)
	}

	_, err = e.svc.Assign(ctx, admin, open, cases.AssignInput{
		UserID: e.satgasB, ReviewDueAt: "20-12-2026", ExamDueAt: examDue,
	}, "")
	appErr = appErrorOf(t, err)
	if appErr.Status != 422 || appErr.Fields["review_due_at"] == "" {
		t.Fatalf("assign format tenggat salah = %+v, ingin 422 review_due_at", appErr)
	}
}

// dueDate mengembalikan tanggal WIB n hari dari sekarang dalam format input.
func dueDate(days int) string {
	return time.Now().In(deadline.Jakarta).AddDate(0, 0, days).Format("2006-01-02")
}

func TestIntegrasiVerifikasi(t *testing.T) {
	e := newIntegrationEnv(t)
	ctx := context.Background()
	satgasA := cases.Actor{UserID: e.satgasA, Role: auth.RoleSatgas}

	t.Run("LENGKAP memindahkan ke penelaahan dan mempertahankan tenggat", func(t *testing.T) {
		reviewDue := time.Now().In(deadline.Jakarta).AddDate(0, 0, 7)
		reportID := e.report(reportSeed{
			suffix: "41", status: "DILAPORKAN", assigned: int64Ptr(e.satgasA), violation: "FISIK",
			reviewDue: &reviewDue,
		})

		result, err := e.svc.Verify(ctx, satgasA, reportID,
			cases.VerificationRequest{Result: "LENGKAP"}, "203.0.113.9")
		if err != nil {
			t.Fatalf("Verify: %v", err)
		}
		if result.Status != "PENELAAHAN" || result.Result != "LENGKAP" {
			t.Fatalf("hasil = %+v", result)
		}

		var (
			status     string
			started    *time.Time
			due        *time.Time
			verifyNote *string
		)
		err = e.pool.QueryRow(ctx, `
			SELECT r.status, r.review_started_at, r.review_due_at,
			       (SELECT note_for_reporter FROM verifications v
			        WHERE v.report_id = r.id ORDER BY v.id DESC LIMIT 1)
			FROM reports r WHERE r.id = $1`, reportID).Scan(&status, &started, &due, &verifyNote)
		if err != nil {
			t.Fatalf("baca status: %v", err)
		}
		if status != "PENELAAHAN" || started == nil || due == nil {
			t.Fatalf("status/tenggat = %q %v %v", status, started, due)
		}
		// Tenggat berasal dari nilai per kasus yang sudah diisi admin, bukan
		// dihitung ulang saat verifikasi.
		if due.In(deadline.Jakarta).Format("2006-01-02") != reviewDue.In(deadline.Jakarta).Format("2006-01-02") {
			t.Errorf("tenggat = %v, ingin %v", due, reviewDue)
		}
		if verifyNote != nil {
			t.Errorf("note_for_reporter = %v, ingin NULL", verifyNote)
		}

		var audits int
		if err := e.pool.QueryRow(ctx, `
			SELECT count(*) FROM audit_logs
			WHERE action = 'VERIFICATION_RECORDED' AND entity = 'report' AND entity_id = $1`,
			reportID).Scan(&audits); err != nil {
			t.Fatalf("hitung audit: %v", err)
		}
		if audits != 1 {
			t.Errorf("audit VERIFICATION_RECORDED = %d, ingin 1", audits)
		}
	})

	t.Run("PERLU_DILENGKAPI menyimpan catatan dan menolak verifikasi kedua", func(t *testing.T) {
		reportID := e.report(reportSeed{
			suffix: "42", status: "DILAPORKAN", assigned: int64Ptr(e.satgasA), violation: "FISIK",
		})

		result, err := e.svc.Verify(ctx, satgasA, reportID,
			cases.VerificationRequest{Result: "PERLU_DILENGKAPI", NoteForReporter: "Lengkapi bukti."}, "")
		if err != nil {
			t.Fatalf("Verify: %v", err)
		}
		if result.Status != "PERLU_DILENGKAPI" {
			t.Fatalf("status = %q", result.Status)
		}

		var note string
		if err := e.pool.QueryRow(ctx, `
			SELECT note_for_reporter FROM verifications
			WHERE report_id = $1 ORDER BY id DESC LIMIT 1`, reportID).Scan(&note); err != nil {
			t.Fatalf("baca catatan: %v", err)
		}
		if note != "Lengkapi bukti." {
			t.Errorf("catatan = %q", note)
		}

		_, err = e.svc.Verify(ctx, satgasA, reportID,
			cases.VerificationRequest{Result: "LENGKAP"}, "")
		appErrStatus(t, err, 409)
	})

	t.Run("bukan PJ dan kasus selesai ditolak", func(t *testing.T) {
		otherPJ := e.report(reportSeed{
			suffix: "43", status: "DILAPORKAN", assigned: int64Ptr(e.satgasB), violation: "FISIK",
		})
		_, err := e.svc.Verify(ctx, satgasA, otherPJ,
			cases.VerificationRequest{Result: "LENGKAP"}, "")
		appErrStatus(t, err, 403)

		closed := e.report(reportSeed{
			suffix: "44", status: "SELESAI", assigned: int64Ptr(e.satgasA), violation: "FISIK",
		})
		_, err = e.svc.Verify(ctx, satgasA, closed,
			cases.VerificationRequest{Result: "LENGKAP"}, "")
		appErrStatus(t, err, 409)
	})

	t.Run("validasi hasil dan catatan", func(t *testing.T) {
		reportID := e.report(reportSeed{
			suffix: "45", status: "DILAPORKAN", assigned: int64Ptr(e.satgasA), violation: "FISIK",
		})
		_, err := e.svc.Verify(ctx, satgasA, reportID,
			cases.VerificationRequest{Result: "PERLU_DILENGKAPI"}, "")
		appErr := appErrorOf(t, err)
		if appErr.Status != 422 || appErr.Fields["note_for_reporter"] == "" {
			t.Fatalf("error = %+v, ingin 422 note_for_reporter", appErr)
		}
	})
}

func TestIntegrasiPihak(t *testing.T) {
	e := newIntegrationEnv(t)
	ctx := context.Background()
	satgasA := cases.Actor{UserID: e.satgasA, Role: auth.RoleSatgas}

	reportID := e.report(reportSeed{
		suffix: "51", status: "PENELAAHAN", assigned: int64Ptr(e.satgasA), violation: "FISIK",
	})

	party, err := e.svc.AddParty(ctx, satgasA, reportID, cases.PartyInput{
		PartyType:       "SAKSI",
		Name:            "Saksi Uji",
		Gender:          "PEREMPUAN",
		Category:        "MAHASISWA",
		Institution:     "Telkom University",
		RelationToOther: "teman sekelas",
	}, "203.0.113.9")
	if err != nil {
		t.Fatalf("AddParty: %v", err)
	}
	if party.ID <= 0 || party.PartyType != "SAKSI" || party.Name != "Saksi Uji" {
		t.Fatalf("party = %+v", party)
	}

	var (
		addedBy *int64
		name    string
	)
	if err := e.pool.QueryRow(ctx, `
		SELECT added_by, name FROM parties WHERE id = $1`, party.ID).Scan(&addedBy, &name); err != nil {
		t.Fatalf("baca pihak: %v", err)
	}
	if addedBy == nil || *addedBy != e.satgasA || name != "Saksi Uji" {
		t.Errorf("pihak tersimpan salah: added_by=%v name=%q", addedBy, name)
	}

	updated, err := e.svc.UpdateParty(ctx, satgasA, reportID, party.ID, cases.PartyUpdate{
		Name:    strPtr("Saksi Diperbarui"),
		Faculty: strPtr("FRI"),
	}, "")
	if err != nil {
		t.Fatalf("UpdateParty: %v", err)
	}
	if updated.Name != "Saksi Diperbarui" || updated.Faculty != "FRI" {
		t.Fatalf("hasil update = %+v", updated)
	}

	var audits int
	if err := e.pool.QueryRow(ctx, `
		SELECT count(*) FROM audit_logs
		WHERE action IN ('PARTY_ADDED','PARTY_UPDATED') AND entity = 'report'
		  AND entity_id = $1`, reportID).Scan(&audits); err != nil {
		t.Fatalf("hitung audit: %v", err)
	}
	if audits != 2 {
		t.Errorf("audit pihak = %d, ingin 2", audits)
	}

	history, err := e.svc.History(ctx, satgasA, reportID)
	if err != nil {
		t.Fatalf("History: %v", err)
	}
	var foundAdded, foundUpdated bool
	for _, item := range history.Items {
		switch item.Title {
		case "Pihak ditambahkan":
			foundAdded = true
		case "Data pihak diperbarui":
			foundUpdated = true
		}
	}
	if !foundAdded || !foundUpdated {
		t.Errorf("riwayat pihak tidak lengkap: %+v", history.Items)
	}

	t.Run("pihak kasus lain tidak dapat diubah", func(t *testing.T) {
		otherReport := e.report(reportSeed{
			suffix: "52", status: "PENELAAHAN", assigned: int64Ptr(e.satgasA), violation: "FISIK",
		})
		otherParty, err := e.svc.AddParty(ctx, satgasA, otherReport, cases.PartyInput{
			PartyType: "AHLI", Name: "Ahli Lain",
		}, "")
		if err != nil {
			t.Fatalf("AddParty lain: %v", err)
		}

		_, err = e.svc.UpdateParty(ctx, satgasA, reportID, otherParty.ID, cases.PartyUpdate{
			Name: strPtr("Coba IDOR"),
		}, "")
		appErrStatus(t, err, 404)
	})

	t.Run("kasus selesai dan bukan PJ ditolak", func(t *testing.T) {
		closed := e.report(reportSeed{
			suffix: "53", status: "SELESAI", assigned: int64Ptr(e.satgasA), violation: "FISIK",
		})
		_, err := e.svc.AddParty(ctx, satgasA, closed, cases.PartyInput{
			PartyType: "SAKSI", Name: "Saksi Tutup",
		}, "")
		appErrStatus(t, err, 409)

		otherPJ := e.report(reportSeed{
			suffix: "54", status: "PENELAAHAN", assigned: int64Ptr(e.satgasB), violation: "FISIK",
		})
		_, err = e.svc.AddParty(ctx, satgasA, otherPJ, cases.PartyInput{
			PartyType: "SAKSI", Name: "Saksi Bukan PJ",
		}, "")
		appErrStatus(t, err, 403)
	})
}

func TestIntegrasiDaftarKasus(t *testing.T) {
	e := newIntegrationEnv(t)
	ctx := context.Background()
	due := time.Now().Add(24 * time.Hour)

	other := e.report(reportSeed{
		suffix: "01", status: "PENELAAHAN", condition: strPtr("DARURAT"),
		assigned: int64Ptr(e.satgasB), violation: "FISIK", reviewDue: &due,
	})
	confidential := e.report(reportSeed{
		suffix: "02", status: "DILAPORKAN", assigned: int64Ptr(e.satgasA),
		confidential: true, violation: "PERUNDUNGAN",
	})
	_ = confidential

	submitted := e.report(reportSeed{
		suffix: "03", status: "REKOMENDASI", assigned: int64Ptr(e.satgasA),
		violation: "PERUNDUNGAN", conclusion: true,
	})
	fresh := e.report(reportSeed{
		suffix: "04", status: "DILAPORKAN", violation: "SEKSUAL",
	})
	_ = confidential

	satgasA := cases.Actor{UserID: e.satgasA, Role: auth.RoleSatgas}

	t.Run("total, urutan darurat, dan proyeksi Satgas", func(t *testing.T) {
		page, err := e.svc.List(ctx, satgasA, cases.Filter{Query: e.prefix, Page: 1, PageSize: 10})
		if err != nil {
			t.Fatalf("List: %v", err)
		}
		if page.Total != 4 {
			t.Fatalf("total = %d, ingin 4", page.Total)
		}
		items, ok := page.Items.([]cases.SatgasListItem)
		if !ok {
			t.Fatalf("tipe items = %T", page.Items)
		}
		if len(items) != 4 {
			t.Fatalf("jumlah items = %d", len(items))
		}
		if items[0].ID != other {
			t.Errorf("kasus DARURAT tidak di urutan pertama: %+v", items[0])
		}
		if items[0].CaseCondition == nil || *items[0].CaseCondition != "DARURAT" {
			t.Errorf("case_condition tidak terbaca: %+v", items[0])
		}
		if items[0].Deadline == nil || items[0].Deadline.State != "MENDEKATI" {
			t.Errorf("tenggat penelaahan tidak dihitung: %+v", items[0].Deadline)
		}
	})

	t.Run("halaman kosong tetap melaporkan total", func(t *testing.T) {
		page, err := e.svc.List(ctx, satgasA, cases.Filter{Query: e.prefix, Page: 2, PageSize: 10})
		if err != nil {
			t.Fatalf("List halaman 2: %v", err)
		}
		if page.Total != 4 || len(page.Items.([]cases.SatgasListItem)) != 0 {
			t.Fatalf("halaman 2 = total %d, items %d", page.Total, len(page.Items.([]cases.SatgasListItem)))
		}
	})

	t.Run("filter status dan assigned", func(t *testing.T) {
		page, err := e.svc.List(ctx, satgasA, cases.Filter{
			Query: e.prefix, Status: "PENELAAHAN", Page: 1, PageSize: 10,
		})
		if err != nil {
			t.Fatalf("List status: %v", err)
		}
		if page.Total != 1 {
			t.Fatalf("filter status total = %d, ingin 1", page.Total)
		}

		page, err = e.svc.List(ctx, satgasA, cases.Filter{
			Query: e.prefix, Assigned: "me", Page: 1, PageSize: 10,
		})
		if err != nil {
			t.Fatalf("List assigned: %v", err)
		}
		if page.Total != 2 {
			t.Fatalf("filter assigned=me total = %d, ingin 2", page.Total)
		}
	})

	t.Run("needs_action hanya untuk Satgas", func(t *testing.T) {
		page, err := e.svc.List(ctx, satgasA, cases.Filter{
			Query: e.prefix, NeedsAction: true, Page: 1, PageSize: 10,
		})
		if err != nil {
			t.Fatalf("List needs_action: %v", err)
		}
		items := page.Items.([]cases.SatgasListItem)
		if len(items) != 1 || items[0].ID != fresh {
			t.Fatalf("needs_action = %+v, ingin hanya kasus %d", items, fresh)
		}

		_, err = e.svc.List(ctx, cases.Actor{UserID: e.pejabat, Role: auth.RolePejabat}, cases.Filter{
			Query: e.prefix, NeedsAction: true, Page: 1, PageSize: 10,
		})
		appErrStatus(t, err, 403)
	})

	t.Run("proyeksi Pejabat tanpa identitas pihak", func(t *testing.T) {
		page, err := e.svc.List(ctx, cases.Actor{UserID: e.pejabat, Role: auth.RolePejabat}, cases.Filter{
			Query: e.prefix, Page: 1, PageSize: 10,
		})
		if err != nil {
			t.Fatalf("List Pejabat: %v", err)
		}
		items, ok := page.Items.([]cases.OfficialListItem)
		if !ok {
			t.Fatalf("tipe items = %T", page.Items)
		}
		if len(items) != 4 {
			t.Fatalf("jumlah items = %d", len(items))
		}

		var reviewed bool
		for _, item := range items {
			if item.ID == submitted {
				reviewed = item.CanReview
			}
		}
		if !reviewed {
			t.Error("kasus yang kesimpulannya diajukan harus can_review")
		}

		raw, err := json.Marshal(items)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		body := string(raw)
		for _, forbidden := range []string{
			"Pelapor-" + e.prefix, "KORBAN-" + e.prefix, "TERLAPOR-" + e.prefix,
			`"reporter"`, `"parties"`, `"chronology"`,
		} {
			if strings.Contains(body, forbidden) {
				t.Errorf("daftar Pejabat membocorkan %q: %s", forbidden, body)
			}
		}
	})
}

func TestIntegrasiDetailKasus(t *testing.T) {
	e := newIntegrationEnv(t)
	ctx := context.Background()

	nik := "NIK-" + e.prefix
	confidential := e.report(reportSeed{
		suffix: "11", status: "DILAPORKAN", assigned: int64Ptr(e.satgasA),
		confidential: true, reporterName: "Rahasia-" + e.prefix,
		reporterIDNumber: nik, violation: "PERUNDUNGAN", caseTaken: true,
	})
	// Tiru alur intake nyata: pelapor adalah korban sehingga parties KORBAN
	// menyalin identitas pelapor.
	if _, err := e.pool.Exec(ctx, `
		UPDATE parties
		SET name = $2, id_number = $3, contact = $4, faculty = 'FRI',
		    program = 'Informatika', relation_to_other = 'Diri sendiri'
		WHERE report_id = $1 AND party_type = 'KORBAN'`,
		confidential, "Rahasia-"+e.prefix, nik, "+628123456789",
	); err != nil {
		t.Fatalf("salin identitas pelapor ke parties KORBAN: %v", err)
	}
	var korbanPartyID int64
	if err := e.pool.QueryRow(ctx, `
		SELECT id FROM parties WHERE report_id = $1 AND party_type = 'KORBAN'`,
		confidential,
	).Scan(&korbanPartyID); err != nil {
		t.Fatalf("baca pihak KORBAN: %v", err)
	}
	var sessionID int64
	if err := e.pool.QueryRow(ctx, `
		INSERT INTO examination_sessions (report_id, examiner_id, session_date, summary)
		VALUES ($1, $2, CURRENT_DATE, 'Sesi uji rahasia')
		RETURNING id`, confidential, e.satgasA,
	).Scan(&sessionID); err != nil {
		t.Fatalf("buat sesi pemeriksaan: %v", err)
	}
	if _, err := e.pool.Exec(ctx, `
		INSERT INTO session_participants (session_id, party_id, role, exam_type)
		VALUES ($1, $2, 'KORBAN', 'KORBAN')`, sessionID, korbanPartyID,
	); err != nil {
		t.Fatalf("buat peserta sesi: %v", err)
	}
	if _, err := e.pool.Exec(ctx, `
		INSERT INTO referrals
			(report_id, service_type, target_party_id, institution, referral_date, follow_up_status, notes, created_by)
		VALUES ($1, 'PSIKOLOGIS', $2, 'Unit Uji', CURRENT_DATE, 'DIPROSES', 'Rujukan uji', $3)`,
		confidential, korbanPartyID, e.satgasA,
	); err != nil {
		t.Fatalf("buat rujukan: %v", err)
	}
	submitted := e.report(reportSeed{
		suffix: "12", status: "REKOMENDASI", assigned: int64Ptr(e.satgasA),
		reporterName: "Pelapor-Umum-" + e.prefix, reporterIDNumber: nik,
		violation: "FISIK", conclusion: true,
	})
	separateVictim := e.report(reportSeed{
		suffix: "13", status: "DILAPORKAN", assigned: int64Ptr(e.satgasA),
		confidential: true, reporterIsVictim: boolPtr(false),
		reporterName:     "Rahasia-BukanKorban-" + e.prefix,
		reporterIDNumber: nik, violation: "PERUNDUNGAN", caseTaken: true,
	})

	t.Run("penyamaran pelapor untuk Satgas non-PJ", func(t *testing.T) {
		view, err := e.svc.Detail(ctx, cases.Actor{UserID: e.satgasB, Role: auth.RoleSatgas}, confidential, "203.0.113.5")
		if err != nil {
			t.Fatalf("Detail: %v", err)
		}
		detail := view.(*cases.SatgasDetail)
		if detail.Reporter == nil || !detail.Reporter.Masked {
			t.Fatalf("identitas pelapor tidak disamarkan: %+v", detail.Reporter)
		}
		if detail.Reporter.Name != "Dirahasiakan" || detail.Reporter.Phone != "" || detail.Reporter.Email != "" {
			t.Errorf("identitas masih bocor: %+v", detail.Reporter)
		}
		if detail.Reporter.IDNumber != "" {
			t.Errorf("NIK pelapor masih terbaca saat disamarkan: %q", detail.Reporter.IDNumber)
		}
		if detail.Reporter.Category != "MAHASISWA" {
			t.Errorf("kategori pelapor seharusnya tetap ada: %q", detail.Reporter.Category)
		}
		if detail.Reporter.Faculty != "" || detail.Reporter.Program != "" {
			t.Errorf("faculty/program pelapor masih terbaca saat disamarkan: %q / %q",
				detail.Reporter.Faculty, detail.Reporter.Program)
		}
		if detail.Reporter.Institution != "Telkom University" {
			t.Errorf("institusi pelapor seharusnya tetap ada: %q", detail.Reporter.Institution)
		}
		if detail.IsPJ {
			t.Error("Satgas non-PJ tidak boleh ditandai PJ")
		}

		var victim *cases.PartyView
		for i := range detail.Parties {
			if detail.Parties[i].PartyType == "KORBAN" {
				victim = &detail.Parties[i]
				break
			}
		}
		if victim == nil {
			t.Fatal("partai KORBAN tidak ada di detail")
		}
		if victim.Name != "Dirahasiakan" || victim.IDNumber != "" || victim.Contact != "" ||
			victim.Faculty != "" || victim.Program != "" || victim.RelationToOther != "" {
			t.Errorf("partai KORBAN masih bocor: %+v", *victim)
		}
		if victim.Gender != "PEREMPUAN" || victim.Category != "MAHASISWA" ||
			victim.Institution != "Telkom University" {
			t.Errorf("field aman partai KORBAN hilang: %+v", *victim)
		}
		if len(detail.Sessions) != 1 || len(detail.Sessions[0].Participants) != 1 ||
			detail.Sessions[0].Participants[0].PartyName != "Dirahasiakan" {
			t.Errorf("nama peserta sesi KORBAN masih bocor: %+v", detail.Sessions)
		}
		if len(detail.Referrals) != 1 || detail.Referrals[0].TargetPartyName == nil ||
			*detail.Referrals[0].TargetPartyName != "Dirahasiakan" {
			t.Errorf("nama target rujukan KORBAN masih bocor: %+v", detail.Referrals)
		}

		raw, err := json.Marshal(detail)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		body := string(raw)
		if strings.Contains(body, `"stored_name"`) || strings.Contains(body, e.prefix+"-11") {
			t.Error("object key bukti tidak boleh dikirim ke klien")
		}
		if strings.Contains(body, nik) {
			t.Error("NIK pelapor rahasia tidak boleh muncul di respons")
		}
		if strings.Contains(body, "Rahasia-"+e.prefix) {
			t.Error("nama pelapor rahasia tidak boleh muncul di respons")
		}
		if strings.Contains(body, "+628123456789") {
			t.Error("kontak pelapor rahasia tidak boleh muncul di respons")
		}
		if strings.Contains(body, "FRI") || strings.Contains(body, "Informatika") {
			t.Error("faculty/program pelapor rahasia tidak boleh muncul di respons")
		}
	})

	t.Run("PJ melihat identitas lengkap", func(t *testing.T) {
		view, err := e.svc.Detail(ctx, cases.Actor{UserID: e.satgasA, Role: auth.RoleSatgas}, confidential, "")
		if err != nil {
			t.Fatalf("Detail PJ: %v", err)
		}
		detail := view.(*cases.SatgasDetail)
		if detail.Reporter == nil || detail.Reporter.Masked {
			t.Fatalf("PJ seharusnya melihat identitas asli: %+v", detail.Reporter)
		}
		if detail.Reporter.Name != "Rahasia-"+e.prefix {
			t.Errorf("nama pelapor = %q", detail.Reporter.Name)
		}
		if detail.Reporter.IDNumber != nik {
			t.Errorf("NIK pelapor = %q, ingin %q", detail.Reporter.IDNumber, nik)
		}
		if detail.Reporter.Category != "MAHASISWA" {
			t.Errorf("kategori pelapor = %q, ingin MAHASISWA", detail.Reporter.Category)
		}
		if detail.Reporter.Faculty != "FRI" || detail.Reporter.Program != "Informatika" {
			t.Errorf("PJ seharusnya melihat faculty/program lengkap: %q / %q",
				detail.Reporter.Faculty, detail.Reporter.Program)
		}
		if !detail.IsPJ || !detail.CanVerify {
			t.Errorf("flag PJ/verifikasi salah: is_pj=%v can_verify=%v", detail.IsPJ, detail.CanVerify)
		}
		var victim *cases.PartyView
		for i := range detail.Parties {
			if detail.Parties[i].PartyType == "KORBAN" {
				victim = &detail.Parties[i]
				break
			}
		}
		if victim == nil {
			t.Fatal("partai KORBAN tidak ada di detail PJ")
		}
		if victim.Name != "Rahasia-"+e.prefix || victim.IDNumber != nik ||
			victim.Contact != "+628123456789" || victim.Faculty != "FRI" ||
			victim.Program != "Informatika" {
			t.Errorf("PJ seharusnya melihat partai KORBAN lengkap: %+v", *victim)
		}
		if len(detail.Sessions) != 1 || len(detail.Sessions[0].Participants) != 1 ||
			detail.Sessions[0].Participants[0].PartyName != "Rahasia-"+e.prefix {
			t.Errorf("nama peserta sesi KORBAN untuk PJ salah: %+v", detail.Sessions)
		}
		if len(detail.Referrals) != 1 || detail.Referrals[0].TargetPartyName == nil ||
			*detail.Referrals[0].TargetPartyName != "Rahasia-"+e.prefix {
			t.Errorf("nama target rujukan KORBAN untuk PJ salah: %+v", detail.Referrals)
		}
	})

	t.Run("partai KORBAN korban terpisah tidak disamarkan", func(t *testing.T) {
		view, err := e.svc.Detail(ctx, cases.Actor{UserID: e.satgasB, Role: auth.RoleSatgas}, separateVictim, "")
		if err != nil {
			t.Fatalf("Detail: %v", err)
		}
		detail := view.(*cases.SatgasDetail)
		if detail.Reporter == nil || !detail.Reporter.Masked ||
			detail.Reporter.Name != "Dirahasiakan" {
			t.Fatalf("pelapor rahasia tidak disamarkan: %+v", detail.Reporter)
		}
		var victim *cases.PartyView
		for i := range detail.Parties {
			if detail.Parties[i].PartyType == "KORBAN" {
				victim = &detail.Parties[i]
				break
			}
		}
		if victim == nil {
			t.Fatal("partai KORBAN tidak ada di detail")
		}
		if victim.Name != "KORBAN-"+e.prefix+"-0" {
			t.Errorf("korban terpisah tidak boleh ikut disamarkan: %+v", *victim)
		}
	})

	t.Run("detail memuat kejadian, tautan, saksi, dan landasan hukum", func(t *testing.T) {
		if _, err := e.pool.Exec(ctx, `
			INSERT INTO report_evidence_links (report_id, url, note)
			VALUES ($1, 'https://youtu.be/uji', 'Rekaman uji')`, submitted); err != nil {
			t.Fatalf("buat tautan: %v", err)
		}
		if _, err := e.pool.Exec(ctx, `
			INSERT INTO report_witnesses (report_id, name, contact, involvement)
			VALUES ($1, $2, '081200000000', 'Melihat langsung')`, submitted, "Saksi-"+e.prefix); err != nil {
			t.Fatalf("buat saksi: %v", err)
		}

		view, err := e.svc.Detail(ctx, cases.Actor{UserID: e.satgasA, Role: auth.RoleSatgas}, submitted, "")
		if err != nil {
			t.Fatalf("Detail: %v", err)
		}
		detail := view.(*cases.SatgasDetail)
		if len(detail.Incidents) == 0 {
			t.Error("kejadian tidak dikembalikan di detail (sumber kronologi R16)")
		}
		if len(detail.EvidenceLinks) != 1 || detail.EvidenceLinks[0].URL != "https://youtu.be/uji" {
			t.Errorf("tautan bukti = %+v", detail.EvidenceLinks)
		}
		if len(detail.Witnesses) != 1 || detail.Witnesses[0].Name != "Saksi-"+e.prefix {
			t.Errorf("saksi = %+v", detail.Witnesses)
		}
		if len(detail.LegalBasis) != 1 || detail.LegalBasis[0].Locator == "" {
			t.Errorf("landasan hukum = %+v", detail.LegalBasis)
		}
		if detail.LegalBasis[0].ReviewStatus == "" || detail.LegalBasis[0].VersionID == "" {
			t.Errorf("landasan hukum tidak menyertakan status/versi: %+v", detail.LegalBasis[0])
		}
	})

	t.Run("Pejabat ditolak sebelum kesimpulan diajukan", func(t *testing.T) {
		_, err := e.svc.Detail(ctx, cases.Actor{UserID: e.pejabat, Role: auth.RolePejabat}, confidential, "")
		appErrStatus(t, err, 403)
	})

	t.Run("Pejabat hanya menerima proyeksi terbatas", func(t *testing.T) {
		view, err := e.svc.Detail(ctx, cases.Actor{UserID: e.pejabat, Role: auth.RolePejabat}, submitted, "")
		if err != nil {
			t.Fatalf("Detail Pejabat: %v", err)
		}
		detail := view.(*cases.OfficialDetail)
		if detail.Conclusion == nil || detail.Conclusion.Summary == "" {
			t.Fatalf("kesimpulan tidak ada: %+v", detail.Conclusion)
		}
		if !detail.CanReview {
			t.Error("can_review harus true")
		}

		raw, err := json.Marshal(detail)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		body := string(raw)
		for _, forbidden := range []string{
			"Pelapor-Umum-" + e.prefix,
			"KORBAN-" + e.prefix,
			"TERLAPOR-" + e.prefix,
			`"chronology"`, `"parties"`, `"reporter"`,
			`"witnesses"`, `"timeline"`, `"evidence_links"`,
		} {
			if strings.Contains(body, forbidden) {
				t.Errorf("detail Pejabat membocorkan %q: %s", forbidden, body)
			}
		}
	})

	t.Run("detail memuat rujukan dan pemulihan untuk PJ", func(t *testing.T) {
		var partyID int64
		if err := e.pool.QueryRow(ctx,
			`SELECT id FROM parties WHERE report_id = $1 ORDER BY id LIMIT 1`, submitted,
		).Scan(&partyID); err != nil {
			t.Fatalf("baca pihak: %v", err)
		}
		if _, err := e.pool.Exec(ctx, `
			INSERT INTO referrals
				(report_id, service_type, target_party_id, institution, referral_date, follow_up_status, notes, created_by)
			VALUES ($1, 'PSIKOLOGIS', $2, 'Unit Layanan Psikologi', CURRENT_DATE, 'DIPROSES', 'Catatan rujukan uji', $3)`,
			submitted, partyID, e.satgasA,
		); err != nil {
			t.Fatalf("buat rujukan: %v", err)
		}
		if _, err := e.pool.Exec(ctx, `
			INSERT INTO recovery_monitorings (report_id, type, note, recorded_at, created_by)
			VALUES ($1, 'PEMANTAUAN', 'Pemantauan uji', CURRENT_DATE, $2)`,
			submitted, e.satgasA,
		); err != nil {
			t.Fatalf("buat pemulihan: %v", err)
		}

		view, err := e.svc.Detail(ctx, cases.Actor{UserID: e.satgasA, Role: auth.RoleSatgas}, submitted, "")
		if err != nil {
			t.Fatalf("Detail PJ: %v", err)
		}
		detail := view.(*cases.SatgasDetail)
		if len(detail.Referrals) != 1 {
			t.Fatalf("jumlah rujukan = %d", len(detail.Referrals))
		}
		item := detail.Referrals[0]
		if item.ServiceType != "PSIKOLOGIS" || item.FollowUpStatus != "DIPROSES" {
			t.Errorf("rujukan = %+v", item)
		}
		if item.TargetPartyID == nil || *item.TargetPartyID != partyID {
			t.Errorf("target pihak = %v, ingin %d", item.TargetPartyID, partyID)
		}
		if item.TargetPartyName == nil || *item.TargetPartyName == "" {
			t.Errorf("nama target pihak kosong: %+v", item.TargetPartyName)
		}
		if len(detail.Recoveries) != 1 {
			t.Fatalf("jumlah pemulihan = %d", len(detail.Recoveries))
		}
		if detail.Recoveries[0].Type != "PEMANTAUAN" {
			t.Errorf("pemulihan = %+v", detail.Recoveries[0])
		}
		if !detail.CanSetCondition || !detail.CanRefer {
			t.Errorf("flag M06 salah: condition=%v refer=%v",
				detail.CanSetCondition, detail.CanRefer)
		}
	})

	t.Run("riwayat menggabungkan status dan aksi", func(t *testing.T) {
		history, err := e.svc.History(ctx, cases.Actor{UserID: e.satgasA, Role: auth.RoleSatgas}, confidential)
		if err != nil {
			t.Fatalf("History: %v", err)
		}
		if len(history.Items) < 2 {
			t.Fatalf("riwayat terlalu pendek: %+v", history.Items)
		}
		var foundTaken, foundSubmitted bool
		for _, item := range history.Items {
			if item.Title == "Kasus diambil" {
				foundTaken = true
			}
			if item.Title == "Laporan diterima" {
				foundSubmitted = true
			}
			if item.Action == "STATUS_CHANGED" {
				t.Error("STATUS_CHANGED tidak boleh muncul sebagai aksi (duplikat status_history)")
			}
		}
		if !foundTaken || !foundSubmitted {
			t.Errorf("riwayat tidak lengkap: %+v", history.Items)
		}

		_, err = e.svc.History(ctx, cases.Actor{UserID: e.pejabat, Role: auth.RolePejabat}, confidential)
		appErrStatus(t, err, 403)
	})
}

func TestIntegrasiDetailTidakDitemukan(t *testing.T) {
	e := newIntegrationEnv(t)
	_, err := e.svc.Detail(context.Background(),
		cases.Actor{UserID: e.satgasA, Role: auth.RoleSatgas}, 9_999_999_999, "")
	appErrStatus(t, err, 404)
}

func TestIntegrasiDetailPhase10(t *testing.T) {
	e := newIntegrationEnv(t)
	ctx := context.Background()

	reportID := e.report(reportSeed{
		suffix: "21", status: "PEMERIKSAAN", assigned: int64Ptr(e.satgasA),
		violation: "FISIK",
	})

	detail := func(userID int64) *cases.SatgasDetail {
		t.Helper()
		view, err := e.svc.Detail(ctx,
			cases.Actor{UserID: userID, Role: auth.RoleSatgas}, reportID, "")
		if err != nil {
			t.Fatalf("Detail: %v", err)
		}
		return view.(*cases.SatgasDetail)
	}

	pj := detail(e.satgasA)
	if !pj.IsPJ || !pj.CanWriteConclusion {
		t.Errorf("PJ tahap PEMERIKSAAN harus dapat menulis kesimpulan: %+v", pj)
	}
	if pj.CanSubmitConclusion || pj.CanRecordDelivery || pj.CanClose {
		t.Errorf("flag terlalu longgar sebelum kesimpulan ada: %+v", pj)
	}

	nonPJ := detail(e.satgasB)
	if nonPJ.CanWriteConclusion || nonPJ.CanSubmitConclusion || nonPJ.CanRecordDelivery || nonPJ.CanClose {
		t.Errorf("Satgas non-PJ tidak boleh mendapat flag tulis M07: %+v", nonPJ)
	}

	var conclusionID int64
	if err := e.pool.QueryRow(ctx, `
		INSERT INTO conclusions (report_id, result, summary, submission_status, created_by)
		VALUES ($1, 'TERBUKTI', 'Ringkasan uji', 'DRAF', $2)
		RETURNING id`, reportID, e.satgasA,
	).Scan(&conclusionID); err != nil {
		t.Fatalf("buat kesimpulan: %v", err)
	}
	if _, err := e.pool.Exec(ctx, `
		INSERT INTO recommendations (conclusion_id, category, severity, description)
		VALUES ($1, 'ADMINISTRATIF', 'SEDANG', 'Teguran tertulis')`, conclusionID,
	); err != nil {
		t.Fatalf("buat rekomendasi: %v", err)
	}

	pj = detail(e.satgasA)
	if !pj.CanSubmitConclusion {
		t.Error("kesimpulan DRAF harus dapat diajukan")
	}
	if len(pj.Recommendations) != 1 || pj.Recommendations[0].Category != "ADMINISTRATIF" {
		t.Errorf("rekomendasi = %+v", pj.Recommendations)
	}
	if pj.Decision != nil || len(pj.Deliveries) != 0 {
		t.Errorf("keputusan/penyampaian belum ada: %+v %+v", pj.Decision, pj.Deliveries)
	}

	if _, err := e.pool.Exec(ctx, `
		UPDATE conclusions SET submission_status = 'DIAJUKAN', submitted_at = now()
		WHERE id = $1`, conclusionID,
	); err != nil {
		t.Fatalf("ajukan kesimpulan: %v", err)
	}
	if _, err := e.pool.Exec(ctx,
		`UPDATE reports SET status = 'PEMANTAUAN' WHERE id = $1`, reportID,
	); err != nil {
		t.Fatalf("ubah status: %v", err)
	}
	if _, err := e.pool.Exec(ctx, `
		INSERT INTO decisions (report_id, official_id, decision_type, sanction_detail, decided_at)
		VALUES ($1, $2, 'SANKSI', 'Teguran tertulis', CURRENT_DATE)`, reportID, e.pejabat,
	); err != nil {
		t.Fatalf("buat keputusan: %v", err)
	}
	if _, err := e.pool.Exec(ctx, `
		INSERT INTO result_deliveries (report_id, delivered_to, delivered_at, name_restored, note, created_by)
		VALUES ($1, 'Korban', CURRENT_DATE, TRUE, 'Disampaikan', $2)`, reportID, e.satgasA,
	); err != nil {
		t.Fatalf("buat penyampaian: %v", err)
	}

	pj = detail(e.satgasA)
	if pj.CanWriteConclusion || pj.CanSubmitConclusion {
		t.Error("kesimpulan yang sudah diajukan tidak boleh ditulis lagi")
	}
	if pj.Decision == nil || pj.Decision.DecisionType != "SANKSI" || pj.Decision.Official == nil {
		t.Errorf("keputusan = %+v", pj.Decision)
	}
	if len(pj.Deliveries) != 1 || !pj.Deliveries[0].NameRestored {
		t.Errorf("penyampaian = %+v", pj.Deliveries)
	}
	if !pj.CanRecordDelivery || !pj.CanClose {
		t.Errorf("flag penutupan salah: delivery=%v close=%v", pj.CanRecordDelivery, pj.CanClose)
	}
}

// TestIntegrasiListMenandaiKemungkinanDuplikat memastikan flag duplikat (SEC-19)
// hanya muncul di proyeksi Satgas dan berisi case_number laporan asal.
func TestIntegrasiListMenandaiKemungkinanDuplikat(t *testing.T) {
	e := newIntegrationEnv(t)
	ctx := context.Background()

	original := e.report(reportSeed{
		suffix: "D1", status: "DILAPORKAN", violation: "PERUNDUNGAN",
	})
	duplicate := e.report(reportSeed{
		suffix: "D2", status: "DILAPORKAN", violation: "PERUNDUNGAN",
	})
	if _, err := e.pool.Exec(ctx,
		`UPDATE reports SET possible_duplicate_of = $1 WHERE id = $2`, original, duplicate); err != nil {
		t.Fatalf("tandai duplikat: %v", err)
	}

	page, err := e.svc.List(ctx, cases.Actor{UserID: e.satgasA, Role: auth.RoleSatgas}, cases.Filter{
		Query: e.prefix, Page: 1, PageSize: 10,
	})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	items, ok := page.Items.([]cases.SatgasListItem)
	if !ok {
		t.Fatalf("tipe items = %T", page.Items)
	}

	wantNumber := e.prefix + "D1"
	var seenOriginal, seenDuplicate bool
	for _, item := range items {
		switch item.ID {
		case original:
			seenOriginal = true
			if item.PossibleDuplicateOf != nil {
				t.Errorf("laporan asal ditandai duplikat: %q", *item.PossibleDuplicateOf)
			}
		case duplicate:
			seenDuplicate = true
			if item.PossibleDuplicateOf == nil || *item.PossibleDuplicateOf != wantNumber {
				t.Errorf("possible_duplicate_of = %v, ingin %q", item.PossibleDuplicateOf, wantNumber)
			}
		}
	}
	if !seenOriginal || !seenDuplicate {
		t.Fatalf("laporan uji tidak ditemukan di daftar: original=%v duplicate=%v", seenOriginal, seenDuplicate)
	}

	raw, err := json.Marshal(items)
	if err != nil {
		t.Fatalf("marshal items: %v", err)
	}
	if !strings.Contains(string(raw), `"possible_duplicate_of":"`+wantNumber+`"`) {
		t.Errorf("respons daftar Satgas tidak memuat possible_duplicate_of: %s", raw)
	}

	detail, err := e.svc.Detail(ctx, cases.Actor{UserID: e.satgasA, Role: auth.RoleSatgas}, duplicate, "")
	if err != nil {
		t.Fatalf("Detail: %v", err)
	}
	satgasDetail, ok := detail.(*cases.SatgasDetail)
	if !ok {
		t.Fatalf("tipe detail = %T", detail)
	}
	if satgasDetail.PossibleDuplicateOf == nil || *satgasDetail.PossibleDuplicateOf != wantNumber {
		t.Errorf("possible_duplicate_of detail = %v, ingin %q", satgasDetail.PossibleDuplicateOf, wantNumber)
	}

	officialPage, err := e.svc.List(ctx, cases.Actor{UserID: e.pejabat, Role: auth.RolePejabat}, cases.Filter{
		Query: e.prefix, Page: 1, PageSize: 10,
	})
	if err != nil {
		t.Fatalf("List Pejabat: %v", err)
	}
	rawOfficial, err := json.Marshal(officialPage.Items)
	if err != nil {
		t.Fatalf("marshal items Pejabat: %v", err)
	}
	if strings.Contains(string(rawOfficial), "possible_duplicate_of") {
		t.Errorf("proyeksi Pejabat memuat possible_duplicate_of: %s", rawOfficial)
	}
}
