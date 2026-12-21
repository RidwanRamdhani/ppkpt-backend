package dashboard_test

// Tes integrasi ini membutuhkan PostgreSQL dengan migrasi terpasang. Isi
// TEST_DATABASE_URL untuk menjalankannya, misalnya:
//
//	TEST_DATABASE_URL=postgres://ppkpt_app:secret@localhost:5432/ppkpt?sslmode=disable go test ./internal/dashboard
//
// Akun uji (username berawalan "test_dashboard_") tidak dihapus karena
// audit_logs append-only mereferensikan users. Laporan uji dihapus di akhir tes.

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/RidwanRamdhani/ppkpt-backend/internal/auth"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/dashboard"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/deadline"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/platform/httpx"
	"github.com/jackc/pgx/v5/pgxpool"
)

type integrationEnv struct {
	t       *testing.T
	pool    *pgxpool.Pool
	svc     *dashboard.Service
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
		svc: dashboard.NewService(pool,
			slog.New(slog.NewTextHandler(io.Discard, nil)),
			dashboard.Options{WarnReviewDays: 2, WarnExamDays: 7}),
	}
	env.satgasA = env.user(auth.RoleSatgas, "satgas_a")
	env.satgasB = env.user(auth.RoleSatgas, "satgas_b")
	env.pejabat = env.user(auth.RolePejabat, "pejabat")
	return env
}

// cleanupReports menghapus laporan uji beserta rekomendasinya. Tabel
// recommendations tidak memakai ON DELETE CASCADE dari conclusions.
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
	if _, err := pool.Exec(ctx,
		`DELETE FROM reports WHERE case_number LIKE $1`, prefix+"%",
	); err != nil {
		t.Logf("bersihkan laporan uji gagal (abaikan): %v", err)
	}
}

func (e *integrationEnv) user(role, label string) int64 {
	e.t.Helper()
	username := fmt.Sprintf("test_dashboard_%s_%s", e.prefix, label)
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

// reportSeed mendeskripsikan satu laporan uji. conclusion/severity hanya diisi
// bila kasus sudah memiliki kesimpulan yang diajukan.
type reportSeed struct {
	suffix           string
	status           string
	channel          string
	createdAt        time.Time
	assigned         *int64
	violation        string
	korbanFaculty    *string
	reportedCategory *string
	conclusion       string
	severity         string
	reviewDue        *time.Time
	examDue          *time.Time
}

func (e *integrationEnv) report(seed reportSeed) int64 {
	e.t.Helper()
	ctx := context.Background()
	caseNumber := e.prefix + seed.suffix

	var id int64
	err := e.pool.QueryRow(ctx, `
		INSERT INTO reports
			(case_number, pin_hash, channel, status, reporter_is_victim,
			 chronology, consent_at, assigned_to, created_at, updated_at,
			 review_due_at, exam_due_at)
		VALUES ($1, 'x', $2, $3, TRUE, 'Kronologi uji dashboard', now(), $4, $5, $5, $6, $7)
		RETURNING id`,
		caseNumber, seed.channel, seed.status, seed.assigned, seed.createdAt,
		seed.reviewDue, seed.examDue,
	).Scan(&id)
	if err != nil {
		e.t.Fatalf("buat laporan %s: %v", caseNumber, err)
	}

	for _, party := range []struct {
		partyType string
		faculty   *string
		category  *string
	}{
		{"KORBAN", seed.korbanFaculty, nil},
		{"TERLAPOR", nil, seed.reportedCategory},
	} {
		if _, err := e.pool.Exec(ctx, `
			INSERT INTO parties (report_id, party_type, name, gender, category, institution, faculty)
			VALUES ($1, $2, $3, 'PEREMPUAN', $4, 'Telkom University', $5)`,
			id, party.partyType, fmt.Sprintf("%s-%s-%s", party.partyType, e.prefix, seed.suffix),
			party.category, party.faculty,
		); err != nil {
			e.t.Fatalf("buat pihak %s: %v", party.partyType, err)
		}
	}

	if _, err := e.pool.Exec(ctx, `
		INSERT INTO report_violations (report_id, violation_id)
		VALUES ($1, $2)`, id, seed.violation,
	); err != nil {
		e.t.Fatalf("buat jenis dugaan: %v", err)
	}

	if _, err := e.pool.Exec(ctx, `
		INSERT INTO status_history (report_id, from_status, to_status, changed_by)
		VALUES ($1, NULL, $2, NULL)`, id, seed.status,
	); err != nil {
		e.t.Fatalf("buat riwayat status: %v", err)
	}

	if seed.conclusion != "" {
		var conclusionID int64
		if err := e.pool.QueryRow(ctx, `
			INSERT INTO conclusions
				(report_id, result, summary, submission_status, submitted_at, created_by)
			VALUES ($1, $2, 'Ringkasan kesimpulan uji', 'DIAJUKAN', now(), $3)
			RETURNING id`, id, seed.conclusion, e.satgasA,
		).Scan(&conclusionID); err != nil {
			e.t.Fatalf("buat kesimpulan: %v", err)
		}
		if seed.severity != "" {
			if _, err := e.pool.Exec(ctx, `
				INSERT INTO recommendations (conclusion_id, category, severity, description)
				VALUES ($1, 'ADMINISTRATIF', $2, 'Rekomendasi uji')`,
				conclusionID, seed.severity,
			); err != nil {
				e.t.Fatalf("buat rekomendasi: %v", err)
			}
		}
	}

	return id
}

// seedReports membuat enam kasus: lima di Maret 2026 dan satu di Februari 2026.
func (e *integrationEnv) seedReports() {
	amp := func(v int64) *int64 { return &v }
	str := func(v string) *string { return &v }

	e.report(reportSeed{
		suffix: "01", status: "DILAPORKAN", channel: "PORTAL",
		createdAt: time.Date(2026, time.March, 10, 9, 0, 0, 0, deadline.Jakarta),
		violation: "PERUNDUNGAN", korbanFaculty: str("FRI"), reportedCategory: str("MAHASISWA"),
	})
	e.report(reportSeed{
		suffix: "02", status: "PENELAAHAN", channel: "HOTLINE",
		createdAt: time.Date(2026, time.March, 15, 9, 0, 0, 0, deadline.Jakarta),
		assigned:  amp(e.satgasA), violation: "FISIK",
		korbanFaculty: str("FTE"), reportedCategory: str("DOSEN"),
	})
	e.report(reportSeed{
		suffix: "03", status: "SELESAI", channel: "TATAP_MUKA",
		createdAt: time.Date(2026, time.March, 20, 9, 0, 0, 0, deadline.Jakarta),
		assigned:  amp(e.satgasB), violation: "PERUNDUNGAN",
		korbanFaculty: str("FRI"), reportedCategory: str("MAHASISWA"),
		conclusion: "TERBUKTI", severity: "SEDANG",
	})
	e.report(reportSeed{
		suffix: "04", status: "REKOMENDASI", channel: "PORTAL",
		createdAt: time.Date(2026, time.February, 10, 9, 0, 0, 0, deadline.Jakarta),
		assigned:  amp(e.satgasA), violation: "SEKSUAL",
		korbanFaculty: str("FRI"), reportedCategory: str("MAHASISWA"),
		conclusion: "TERBUKTI", severity: "BERAT",
	})
	e.report(reportSeed{
		suffix: "05", status: "PEMERIKSAAN", channel: "HOTLINE",
		createdAt: time.Date(2026, time.March, 5, 9, 0, 0, 0, deadline.Jakarta),
		assigned:  amp(e.satgasA), violation: "FISIK",
	})
	e.report(reportSeed{
		suffix: "06", status: "KEPUTUSAN", channel: "PORTAL",
		createdAt: time.Date(2026, time.March, 28, 9, 0, 0, 0, deadline.Jakarta),
		assigned:  amp(e.satgasB), violation: "PERUNDUNGAN",
		korbanFaculty: str("FRI"), reportedCategory: str("MAHASISWA"),
		conclusion: "TIDAK_TERBUKTI",
	})
}

func monthFilter(year int, month time.Month) dashboard.Filter {
	from := time.Date(year, month, 1, 0, 0, 0, 0, deadline.Jakarta)
	return dashboard.Filter{
		Kind: dashboard.PeriodMonth, Year: year, Month: int(month),
		From: from, To: from.AddDate(0, 1, 0),
	}
}

func semesterFilter(year, semester int) dashboard.Filter {
	from := time.Date(year, time.January, 1, 0, 0, 0, 0, deadline.Jakarta)
	if semester == 2 {
		from = time.Date(year, time.July, 1, 0, 0, 0, 0, deadline.Jakarta)
	}
	return dashboard.Filter{
		Kind: dashboard.PeriodSemester, Year: year, Semester: semester,
		From: from, To: from.AddDate(0, 6, 0),
	}
}

func bucketCount(buckets []dashboard.Bucket, label string) int64 {
	for _, b := range buckets {
		if b.Label == label {
			return b.Count
		}
	}
	return -1
}

func trendCount(trend []dashboard.MonthBucket, month string) int64 {
	for _, t := range trend {
		if t.Month == month {
			return t.Count
		}
	}
	return -1
}

func officerCases(list []dashboard.OfficerLoad, officerID int64) (int64, bool) {
	for _, o := range list {
		if o.OfficerID == officerID {
			return o.ActiveCases, true
		}
	}
	return 0, false
}

func assertForbidden(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("ingin error 403, dapat nil")
	}
	if status := httpx.FromError(err).Status; status != 403 {
		t.Fatalf("status = %d, ingin 403 (%v)", status, err)
	}
}

func TestIntegrationSummary(t *testing.T) {
	env := newIntegrationEnv(t)
	env.seedReports()
	ctx := context.Background()

	satgas := dashboard.Actor{UserID: env.satgasA, Role: auth.RoleSatgas}
	pejabat := dashboard.Actor{UserID: env.pejabat, Role: auth.RolePejabat}

	summary, err := env.svc.Summary(ctx, satgas, monthFilter(2026, time.March))
	if err != nil {
		t.Fatalf("Summary: %v", err)
	}
	if summary.TotalCases != 5 {
		t.Errorf("total kasus Maret = %d, ingin 5", summary.TotalCases)
	}
	wantStatus := map[string]int64{
		"DILAPORKAN": 1, "PERLU_DILENGKAPI": 0, "PENELAAHAN": 1, "PEMERIKSAAN": 1,
		"REKOMENDASI": 0, "KEPUTUSAN": 1, "PEMANTAUAN": 0, "SELESAI": 1,
	}
	for label, want := range wantStatus {
		if got := bucketCount(summary.ByStatus, label); got != want {
			t.Errorf("status %s = %d, ingin %d", label, got, want)
		}
	}
	if len(summary.MonthlyTrend) != 1 || trendCount(summary.MonthlyTrend, "2026-03") != 5 {
		t.Errorf("tren Maret = %+v, ingin satu titik 2026-03=5", summary.MonthlyTrend)
	}

	// Pejabat boleh membaca agregat yang sama.
	if _, err := env.svc.Summary(ctx, pejabat, monthFilter(2026, time.March)); err != nil {
		t.Fatalf("Summary Pejabat: %v", err)
	}

	semester, err := env.svc.Summary(ctx, satgas, semesterFilter(2026, 1))
	if err != nil {
		t.Fatalf("Summary semester: %v", err)
	}
	if semester.TotalCases != 6 {
		t.Errorf("total kasus semester 1 = %d, ingin 6", semester.TotalCases)
	}
	if len(semester.MonthlyTrend) != 6 {
		t.Fatalf("tren semester = %+v, ingin 6 bulan", semester.MonthlyTrend)
	}
	if got := trendCount(semester.MonthlyTrend, "2026-02"); got != 1 {
		t.Errorf("tren 2026-02 = %d, ingin 1", got)
	}
	if got := trendCount(semester.MonthlyTrend, "2026-03"); got != 5 {
		t.Errorf("tren 2026-03 = %d, ingin 5", got)
	}
	if got := trendCount(semester.MonthlyTrend, "2026-01"); got != 0 {
		t.Errorf("tren 2026-01 = %d, ingin 0", got)
	}
}

func TestIntegrationDistribution(t *testing.T) {
	env := newIntegrationEnv(t)
	env.seedReports()
	ctx := context.Background()

	resp, err := env.svc.Distribution(ctx,
		dashboard.Actor{UserID: env.pejabat, Role: auth.RolePejabat},
		monthFilter(2026, time.March))
	if err != nil {
		t.Fatalf("Distribution: %v", err)
	}

	checks := []struct {
		name   string
		bucket []dashboard.Bucket
		label  string
		want   int64
	}{
		{"jenis PERUNDUNGAN", resp.ByViolationType, "PERUNDUNGAN", 3},
		{"jenis FISIK", resp.ByViolationType, "FISIK", 2},
		{"kanal PORTAL", resp.ByChannel, "PORTAL", 2},
		{"kanal HOTLINE", resp.ByChannel, "HOTLINE", 2},
		{"kanal TATAP_MUKA", resp.ByChannel, "TATAP_MUKA", 1},
		{"fakultas FRI", resp.ByFaculty, "FRI", 3},
		{"fakultas FTE", resp.ByFaculty, "FTE", 1},
		{"fakultas tidak diketahui", resp.ByFaculty, "TIDAK_DIKETAHUI", 1},
		{"kategori MAHASISWA", resp.ByReportedCategory, "MAHASISWA", 3},
		{"kategori DOSEN", resp.ByReportedCategory, "DOSEN", 1},
		{"kategori tidak diketahui", resp.ByReportedCategory, "TIDAK_DIKETAHUI", 1},
		{"sanksi SEDANG", resp.BySanctionSeverity, "SEDANG", 1},
		{"status SELESAI", resp.ByStatus, "SELESAI", 1},
	}
	for _, check := range checks {
		if got := bucketCount(check.bucket, check.label); got != check.want {
			t.Errorf("%s = %d, ingin %d", check.name, got, check.want)
		}
	}

	// Rekomendasi BERAT berasal dari Februari sehingga tidak masuk periode Maret.
	// Kategori tanpa kasus tidak muncul pada respons distribusi.
	if got := bucketCount(resp.BySanctionSeverity, "BERAT"); got > 0 {
		t.Errorf("sanksi BERAT di Maret = %d, ingin tidak ada", got)
	}
}

// TestIntegrationSanctionSeverityFromAnalyses memastikan dimensi D35 memakai
// level sanksi terpilih pada case_analyses untuk kasus dengan analisis, dan
// fallback severity rekomendasi lama tetap dipakai bila belum ada analisis.
func TestIntegrationSanctionSeverityFromAnalyses(t *testing.T) {
	env := newIntegrationEnv(t)
	ctx := context.Background()
	amp := func(v int64) *int64 { return &v }
	str := func(v string) *string { return &v }
	reportID := env.report(reportSeed{
		suffix: "11", status: "REKOMENDASI", channel: "PORTAL",
		createdAt: time.Date(2026, time.March, 12, 9, 0, 0, 0, deadline.Jakarta),
		assigned:  amp(env.satgasA), violation: "SEKSUAL",
		korbanFaculty: str("FRI"), reportedCategory: str("MAHASISWA"),
		conclusion: "TERBUKTI", severity: "SEDANG",
	})
	var partyID int64
	if err := env.pool.QueryRow(ctx, `
		SELECT id FROM parties WHERE report_id = $1 AND party_type = 'TERLAPOR'`,
		reportID).Scan(&partyID); err != nil {
		t.Fatalf("baca terlapor: %v", err)
	}
	var analysisID int64
	if err := env.pool.QueryRow(ctx, `
		INSERT INTO case_analyses
			(report_id, party_id, outcome, track, violation_id, sanction_id, master_version_id, created_by)
		VALUES ($1, $2, 'TERBUKTI', 'PPKPT', 'SEKSUAL', 'S006', 'PM55_V1', $3)
		RETURNING id`,
		reportID, partyID, env.satgasA).Scan(&analysisID); err != nil {
		t.Fatalf("buat analisis: %v", err)
	}
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO case_analysis_sanctions (analysis_id, sanction_id)
		VALUES ($1, 'S006')`, analysisID); err != nil {
		t.Fatalf("buat pivot sanksi analisis: %v", err)
	}
	// Sanksi tambahan (teks bebas) ber-severity ikut dihitung pada distribusi.
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO case_analysis_sanctions_custom (analysis_id, label, severity)
		VALUES ($1, 'Sanksi tambahan uji', 'RINGAN')`, analysisID); err != nil {
		t.Fatalf("buat sanksi tambahan analisis: %v", err)
	}
	// Sanksi tambahan tanpa severity tidak dihitung.
	if _, err := env.pool.Exec(ctx, `
		INSERT INTO case_analysis_sanctions_custom (analysis_id, label, severity)
		VALUES ($1, 'Sanksi tambahan tanpa tingkat', NULL)`, analysisID); err != nil {
		t.Fatalf("buat sanksi tambahan tanpa tingkat: %v", err)
	}

	resp, err := env.svc.Distribution(ctx,
		dashboard.Actor{UserID: env.pejabat, Role: auth.RolePejabat},
		monthFilter(2026, time.March))
	if err != nil {
		t.Fatalf("Distribution: %v", err)
	}
	if got := bucketCount(resp.BySanctionSeverity, "BERAT"); got != 1 {
		t.Errorf("sanksi BERAT dari analisis = %d, ingin 1", got)
	}
	if got := bucketCount(resp.BySanctionSeverity, "RINGAN"); got != 1 {
		t.Errorf("sanksi custom RINGAN dari analisis = %d, ingin 1", got)
	}
	if got := bucketCount(resp.BySanctionSeverity, "SEDANG"); got > 0 {
		t.Errorf("fallback SEDANG seharusnya tidak dipakai saat analisis ada: %d", got)
	}
}

func TestIntegrationWorkload(t *testing.T) {
	env := newIntegrationEnv(t)
	env.seedReports()
	ctx := context.Background()

	resp, err := env.svc.Workload(ctx,
		dashboard.Actor{UserID: env.satgasA, Role: auth.RoleSatgas})
	if err != nil {
		t.Fatalf("Workload: %v", err)
	}
	if resp.Me.UserID != env.satgasA || resp.Me.ActiveCases != 3 {
		t.Errorf("me = %+v, ingin user %d dengan 3 kasus aktif", resp.Me, env.satgasA)
	}
	if got, ok := officerCases(resp.ByOfficer, env.satgasA); !ok || got != 3 {
		t.Errorf("beban satgasA = %d (ada=%v), ingin 3", got, ok)
	}
	// Kasus 03 milik satgasB sudah SELESAI sehingga tidak dihitung.
	if got, ok := officerCases(resp.ByOfficer, env.satgasB); !ok || got != 1 {
		t.Errorf("beban satgasB = %d (ada=%v), ingin 1", got, ok)
	}
}

func TestIntegrationOtorisasi(t *testing.T) {
	env := newIntegrationEnv(t)
	env.seedReports()
	ctx := context.Background()

	// Workload hanya untuk Satgas (D36).
	_, err := env.svc.Workload(ctx,
		dashboard.Actor{UserID: env.pejabat, Role: auth.RolePejabat})
	assertForbidden(t, err)

	// Role di luar matriks ditolak pada seluruh endpoint agregat.
	unknown := dashboard.Actor{UserID: 999, Role: "UNKNOWN"}
	if _, err := env.svc.Summary(ctx, unknown, monthFilter(2026, time.March)); !isForbidden(err) {
		t.Errorf("Summary role tak dikenal: %v, ingin 403", err)
	}
	if _, err := env.svc.Distribution(ctx, unknown, monthFilter(2026, time.March)); !isForbidden(err) {
		t.Errorf("Distribution role tak dikenal: %v, ingin 403", err)
	}
	if _, err := env.svc.Workload(ctx, unknown); !isForbidden(err) {
		t.Errorf("Workload role tak dikenal: %v, ingin 403", err)
	}
}

func isForbidden(err error) bool {
	return err != nil && httpx.FromError(err).Status == 403
}

// seedDeadlineReports membuat kasus terbuka dengan tenggat relatif terhadap
// hari ini (WIB) agar indikator FR-44 teruji tanpa bergantung tanggal fixture.
func (e *integrationEnv) seedDeadlineReports() {
	e.t.Helper()
	now := time.Now().In(deadline.Jakarta)
	today := time.Date(now.Year(), now.Month(), now.Day(), 10, 0, 0, 0, deadline.Jakarta)
	due := func(days int) *time.Time {
		at := today.AddDate(0, 0, days)
		return &at
	}
	created := today.AddDate(0, 0, -10)

	e.report(reportSeed{
		suffix: "11", status: "PENELAAHAN", channel: "HOTLINE",
		createdAt: created, violation: "FISIK", reviewDue: due(-1),
	})
	e.report(reportSeed{
		suffix: "12", status: "PENELAAHAN", channel: "HOTLINE",
		createdAt: created, violation: "FISIK", reviewDue: due(1),
	})
	e.report(reportSeed{
		suffix: "13", status: "PENELAAHAN", channel: "HOTLINE",
		createdAt: created, violation: "FISIK", reviewDue: due(30),
	})
	e.report(reportSeed{
		suffix: "14", status: "PEMERIKSAAN", channel: "HOTLINE",
		createdAt: created, violation: "FISIK", examDue: due(3),
	})
	e.report(reportSeed{
		suffix: "15", status: "PEMERIKSAAN", channel: "HOTLINE",
		createdAt: created, violation: "FISIK", examDue: due(-2),
	})
}

func TestIntegrationDeadlines(t *testing.T) {
	env := newIntegrationEnv(t)
	env.seedReports()
	ctx := context.Background()
	actor := dashboard.Actor{UserID: env.satgasA, Role: auth.RoleSatgas}
	filter := monthFilter(2026, time.March)

	// Indikator tenggat bersifat kondisi saat ini, sehingga pengujian memakai
	// selisih sebelum/sesudah agar tidak terpengaruh data lain di database.
	before, err := env.svc.Distribution(ctx, actor, filter)
	if err != nil {
		t.Fatalf("Distribution awal: %v", err)
	}

	env.seedDeadlineReports()

	after, err := env.svc.Distribution(ctx, actor, filter)
	if err != nil {
		t.Fatalf("Distribution akhir: %v", err)
	}

	checks := []struct {
		name      string
		before    int64
		after     int64
		wantDelta int64
	}{
		{"penelaahan mendekati", before.Deadlines.Review.Approaching, after.Deadlines.Review.Approaching, 1},
		{"penelaahan melewati", before.Deadlines.Review.Overdue, after.Deadlines.Review.Overdue, 1},
		{"pemeriksaan mendekati", before.Deadlines.Exam.Approaching, after.Deadlines.Exam.Approaching, 1},
		{"pemeriksaan melewati", before.Deadlines.Exam.Overdue, after.Deadlines.Exam.Overdue, 1},
	}
	for _, check := range checks {
		if delta := check.after - check.before; delta != check.wantDelta {
			t.Errorf("%s: delta = %d, ingin %d", check.name, delta, check.wantDelta)
		}
	}
}

type statusTransition struct {
	status string
	at     time.Time
}

// stageReport membuat laporan dengan riwayat status eksplisit untuk menguji
// rata-rata lama tahap tanpa bergantung isi database lain.
func (e *integrationEnv) stageReport(suffix, finalStatus string, createdAt time.Time, transitions []statusTransition) {
	e.t.Helper()
	ctx := context.Background()
	caseNumber := e.prefix + suffix

	var id int64
	err := e.pool.QueryRow(ctx, `
		INSERT INTO reports
			(case_number, pin_hash, channel, status, reporter_is_victim,
			 chronology, consent_at, created_at, updated_at)
		VALUES ($1, 'x', 'HOTLINE', $2, TRUE, 'Kronologi uji durasi tahap', now(), $3, $3)
		RETURNING id`,
		caseNumber, finalStatus, createdAt,
	).Scan(&id)
	if err != nil {
		e.t.Fatalf("buat laporan durasi %s: %v", caseNumber, err)
	}

	previous := ""
	for _, tr := range transitions {
		var from any
		if previous != "" {
			from = previous
		}
		if _, err := e.pool.Exec(ctx, `
			INSERT INTO status_history (report_id, from_status, to_status, changed_at)
			VALUES ($1, $2, $3, $4)`, id, from, tr.status, tr.at,
		); err != nil {
			e.t.Fatalf("buat riwayat durasi: %v", err)
		}
		previous = tr.status
	}
}

func TestIntegrationStageDuration(t *testing.T) {
	env := newIntegrationEnv(t)
	ctx := context.Background()

	day := func(year int, month time.Month, d int) time.Time {
		return time.Date(year, month, d, 9, 0, 0, 0, deadline.Jakarta)
	}

	// Laporan 21: lima tahap selesai dengan durasi 2, 10, 20, 2, 6 hari.
	env.stageReport("21", "SELESAI", day(2001, time.January, 1), []statusTransition{
		{"DILAPORKAN", day(2001, time.January, 1)},
		{"PENELAAHAN", day(2001, time.January, 3)},
		{"PEMERIKSAAN", day(2001, time.January, 13)},
		{"REKOMENDASI", day(2001, time.February, 2)},
		{"KEPUTUSAN", day(2001, time.February, 4)},
		{"SELESAI", day(2001, time.February, 10)},
	})
	// Laporan 22: 3 hari di DILAPORKAN, lalu masih di PENELAAHAN (tidak dihitung).
	env.stageReport("22", "PENELAAHAN", day(2001, time.March, 1), []statusTransition{
		{"DILAPORKAN", day(2001, time.March, 1)},
		{"PENELAAHAN", day(2001, time.March, 4)},
	})

	filter := dashboard.Filter{
		Kind: dashboard.PeriodYear, Year: 2001,
		From: day(2001, time.January, 1),
		To:   day(2002, time.January, 1),
	}
	resp, err := env.svc.Distribution(ctx,
		dashboard.Actor{UserID: env.satgasA, Role: auth.RoleSatgas}, filter)
	if err != nil {
		t.Fatalf("Distribution: %v", err)
	}

	want := map[string]float64{
		"DILAPORKAN":  2.5,
		"PENELAAHAN":  10,
		"PEMERIKSAAN": 20,
		"REKOMENDASI": 2,
		"KEPUTUSAN":   6,
	}
	for stage, wantDays := range want {
		got, ok := stageAverage(resp.AverageStageDays, stage)
		if !ok {
			t.Errorf("tahap %s tidak ada pada average_stage_days", stage)
			continue
		}
		if diff := got - wantDays; diff > 0.001 || diff < -0.001 {
			t.Errorf("rata-rata %s = %.2f hari, ingin %.2f", stage, got, wantDays)
		}
	}
	if _, ok := stageAverage(resp.AverageStageDays, "SELESAI"); ok {
		t.Error("SELESAI tidak boleh muncul: belum ada transisi berikutnya")
	}
}

func stageAverage(list []dashboard.StageDuration, stage string) (float64, bool) {
	for _, item := range list {
		if item.Stage == stage {
			return item.AverageDays, true
		}
	}
	return 0, false
}
