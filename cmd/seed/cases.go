package main

// Generator data uji untuk dashboard (Phase 11 PR 2). Data yang dibuat murni
// dummy: tanpa berkas bukti dan tanpa data nyata. Kasus ditandai pada kolom
// chronology dengan caseSeedMarker agar -reset-cases dapat menghapusnya tanpa
// menyentuh data lain.

import (
	"context"
	"fmt"
	"io"
	"math/rand"
	"strings"
	"time"

	"github.com/RidwanRamdhani/ppkpt-backend/internal/deadline"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/master"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

const (
	// caseSeedMarker menandai laporan buatan -cases.
	caseSeedMarker = "[seed-cases]"
	// caseChunkSize membatasi jumlah baris per INSERT agar jumlah parameter
	// tetap jauh di bawah batas PostgreSQL.
	caseChunkSize = 500
)

var (
	seedChannels = []string{"PORTAL", "HOTLINE", "TATAP_MUKA", "RUJUKAN"}

	seedStatuses = []string{
		"DILAPORKAN", "PERLU_DILENGKAPI", "PENELAAHAN", "PEMERIKSAAN",
		"REKOMENDASI", "KEPUTUSAN", "PEMANTAUAN", "SELESAI",
	}
	seedStatusWeights = []int{10, 5, 10, 10, 10, 10, 10, 35}

	seedFaculties = []string{
		"FRI", "FTE", "FEB", "FIF", "FIT", "FIK", "FTI", "LAINNYA",
	}
	seedCategories = []string{
		"MAHASISWA", "DOSEN", "TENAGA_KEPENDIDIKAN", "LAINNYA",
	}
	seedSeverities               = []string{"RINGAN", "SEDANG", "BERAT"}
	seedRecommendationCategories = []string{"ADMINISTRATIF", "AKADEMIK", "KEPEGAWAIAN"}

	// seedStatusPaths adalah jalur transisi yang sah menuju tiap status.
	seedStatusPaths = map[string][]string{
		"DILAPORKAN":       {"DILAPORKAN"},
		"PERLU_DILENGKAPI": {"DILAPORKAN", "PERLU_DILENGKAPI"},
		"PENELAAHAN":       {"DILAPORKAN", "PENELAAHAN"},
		"PEMERIKSAAN":      {"DILAPORKAN", "PENELAAHAN", "PEMERIKSAAN"},
		"REKOMENDASI":      {"DILAPORKAN", "PENELAAHAN", "PEMERIKSAAN", "REKOMENDASI"},
		"KEPUTUSAN":        {"DILAPORKAN", "PENELAAHAN", "PEMERIKSAAN", "REKOMENDASI", "KEPUTUSAN"},
		"PEMANTAUAN":       {"DILAPORKAN", "PENELAAHAN", "PEMERIKSAAN", "REKOMENDASI", "KEPUTUSAN", "PEMANTAUAN"},
		"SELESAI":          {"DILAPORKAN", "PENELAAHAN", "PEMERIKSAAN", "REKOMENDASI", "KEPUTUSAN", "SELESAI"},
	}
)

type statusTransitionSeed struct {
	from string
	to   string
	at   time.Time
}

type seedReport struct {
	id          int64
	caseNumber  string
	channel     string
	status      string
	assigned    *int64
	createdAt   time.Time
	reviewStart *time.Time
	reviewDue   *time.Time
	examStart   *time.Time
	examDue     *time.Time
	violationID string
	faculty     string
	category    string
	history     []statusTransitionSeed
	conclusion  string
	severity    string
}

// seedCases membuat n laporan dummy beserta data turunannya dalam beberapa
// transaksi batch. Aman dipanggil tanpa akun petugas, tetapi kesimpulan hanya
// dibuat bila sudah ada pengguna (created_by wajib).
func seedCases(ctx context.Context, pool *pgxpool.Pool, n int, stdout io.Writer) error {
	if n <= 0 {
		return nil
	}

	pinHash, err := bcrypt.GenerateFromPassword([]byte("000000"), bcrypt.MinCost)
	if err != nil {
		return fmt.Errorf("hash PIN dummy: %w", err)
	}

	satgasIDs, err := activeSatgasIDs(ctx, pool)
	if err != nil {
		return err
	}
	authorID, err := anyUserID(ctx, pool)
	if err != nil {
		return err
	}

	rng := rand.New(rand.NewSource(time.Now().UnixNano())) //nolint:gosec // data dummy, bukan kriptografi
	now := time.Now().In(deadline.Jakarta)

	reports, err := insertSeedReports(ctx, pool, n, pinHash, satgasIDs, authorID != nil, rng, now)
	if err != nil {
		return err
	}
	if err := insertSeedChildren(ctx, pool, reports, authorID, rng); err != nil {
		return err
	}

	sayf(stdout, "Dibuat %d kasus dummy dashboard (tanpa berkas bukti).\n", len(reports))
	return nil
}

// resetSeedCases menghapus seluruh laporan yang ditandai caseSeedMarker.
// Rekomendasi dihapus lebih dulu karena tabelnya tidak memakai ON DELETE
// CASCADE dari conclusions.
func resetSeedCases(ctx context.Context, pool *pgxpool.Pool) (int64, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // aman setelah Commit

	pattern := caseSeedMarker + "%"
	if _, err := tx.Exec(ctx, `
		DELETE FROM recommendations
		WHERE conclusion_id IN (
			SELECT c.id FROM conclusions c
			JOIN reports r ON r.id = c.report_id
			WHERE r.chronology LIKE $1
		)`, pattern,
	); err != nil {
		return 0, fmt.Errorf("hapus rekomendasi dummy: %w", err)
	}

	tag, err := tx.Exec(ctx, `DELETE FROM reports WHERE chronology LIKE $1`, pattern)
	if err != nil {
		return 0, fmt.Errorf("hapus laporan dummy: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

func activeSatgasIDs(ctx context.Context, pool *pgxpool.Pool) ([]int64, error) {
	rows, err := pool.Query(ctx, `SELECT id FROM users WHERE role = 'SATGAS' AND is_active ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("baca akun Satgas: %w", err)
	}
	defer rows.Close()

	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func anyUserID(ctx context.Context, pool *pgxpool.Pool) (*int64, error) {
	var id int64
	err := pool.QueryRow(ctx, `
		SELECT id FROM users
		ORDER BY (role = 'SATGAS') DESC, id
		LIMIT 1`).Scan(&id)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, fmt.Errorf("baca pengguna: %w", err)
	}
	return &id, nil
}

// insertSeedReports membuat laporan sampai n baris berhasil masuk. Nomor kasus
// yang bentrok dengan data lama dilewati (ON CONFLICT DO NOTHING) lalu
// digantikan baris baru.
func insertSeedReports(
	ctx context.Context,
	pool *pgxpool.Pool,
	n int,
	pinHash []byte,
	satgasIDs []int64,
	authorAvailable bool,
	rng *rand.Rand,
	now time.Time,
) ([]*seedReport, error) {
	inserted := make([]*seedReport, 0, n)
	attempts := 0

	for len(inserted) < n {
		if attempts > n*5 {
			return nil, fmt.Errorf("gagal membuat %d kasus dummy setelah %d percobaan", n, attempts)
		}

		batchSize := caseChunkSize
		if remaining := n - len(inserted); remaining < batchSize {
			batchSize = remaining
		}
		batch := generateReportBatch(rng, now, satgasIDs, authorAvailable, batchSize)
		attempts += batchSize

		if err := insertReportBatch(ctx, pool, batch, pinHash); err != nil {
			return nil, err
		}
		for _, report := range batch {
			if report.id > 0 {
				inserted = append(inserted, report)
			}
		}
	}
	return inserted, nil
}

func generateReportBatch(
	rng *rand.Rand,
	now time.Time,
	satgasIDs []int64,
	authorAvailable bool,
	size int,
) []*seedReport {
	batch := make([]*seedReport, 0, size)
	seen := make(map[string]struct{}, size)
	for len(batch) < size {
		report := newSeedReport(rng, now, satgasIDs, authorAvailable)
		if _, exists := seen[report.caseNumber]; exists {
			continue
		}
		seen[report.caseNumber] = struct{}{}
		batch = append(batch, report)
	}
	return batch
}

func newSeedReport(rng *rand.Rand, now time.Time, satgasIDs []int64, authorAvailable bool) *seedReport {
	status := seedStatuses[pickWeighted(rng, seedStatusWeights)]
	channel := seedChannels[rng.Intn(len(seedChannels))]
	createdAt := now.Add(-time.Duration(rng.Int63n(int64(365 * 24 * time.Hour))))

	violationID := master.ViolationIDs[rng.Intn(len(master.ViolationIDs))] // ID master (0009)
	report := &seedReport{
		caseNumber:  randomCaseNumber(rng),
		channel:     channel,
		status:      status,
		createdAt:   createdAt,
		violationID: violationID,
		faculty:     seedFaculties[rng.Intn(len(seedFaculties))],
		category:    seedCategories[rng.Intn(len(seedCategories))],
	}

	if len(satgasIDs) > 0 && rng.Intn(100) < 70 && status != "DILAPORKAN" && status != "PERLU_DILENGKAPI" {
		assigned := satgasIDs[rng.Intn(len(satgasIDs))]
		report.assigned = &assigned
	}

	path := seedStatusPaths[status]
	times := seedHistoryTimes(rng, createdAt, now, path)
	for i, stage := range path {
		from := ""
		if i > 0 {
			from = path[i-1]
		}
		report.history = append(report.history, statusTransitionSeed{from: from, to: stage, at: times[i]})

		switch stage {
		case "PENELAAHAN":
			start := times[i]
			due := start.AddDate(0, 0, 7)
			report.reviewStart, report.reviewDue = &start, &due
		case "PEMERIKSAAN":
			start := times[i]
			due := start.AddDate(0, 0, 30)
			report.examStart, report.examDue = &start, &due
		}
	}

	// Kasus yang masih terbuka diberi tenggat relatif hari ini agar indikator
	// dashboard menampilkan campuran normal, mendekati, dan melewati.
	today := startOfWIBDay(now)
	switch status {
	case "PENELAAHAN":
		due := today.AddDate(0, 0, rng.Intn(16)-3)
		report.reviewDue = &due
	case "PEMERIKSAAN":
		due := today.AddDate(0, 0, rng.Intn(21)-5)
		report.examDue = &due
	}

	// Kesimpulan hanya untuk kasus yang sudah melewati pemeriksaan.
	switch status {
	case "REKOMENDASI", "KEPUTUSAN", "PEMANTAUAN", "SELESAI":
		if authorAvailable && rng.Intn(100) < 80 {
			if rng.Intn(100) < 55 {
				report.conclusion = "TERBUKTI"
				report.severity = seedSeverities[rng.Intn(len(seedSeverities))]
			} else {
				report.conclusion = "TIDAK_TERBUKTI"
			}
		}
	}

	return report
}

// seedHistoryTimes membagi rentang createdAt..now menjadi beberapa waktu
// transisi yang naik secara monoton.
func seedHistoryTimes(rng *rand.Rand, createdAt, now time.Time, path []string) []time.Time {
	times := make([]time.Time, len(path))
	times[0] = createdAt
	if len(path) == 1 {
		return times
	}

	span := now.Sub(createdAt)
	if span <= time.Minute {
		span = time.Minute
	}
	for i := 1; i < len(path); i++ {
		fraction := (float64(i) + rng.Float64()*0.6 - 0.3) / float64(len(path))
		if fraction < 0.02 {
			fraction = 0.02
		}
		if fraction > 1 {
			fraction = 1
		}
		at := createdAt.Add(time.Duration(float64(span) * fraction))
		if !at.After(times[i-1]) {
			at = times[i-1].Add(time.Hour)
		}
		if at.After(now) {
			at = now
		}
		times[i] = at
	}
	return times
}

func pickWeighted(rng *rand.Rand, weights []int) int {
	total := 0
	for _, weight := range weights {
		total += weight
	}
	if total <= 0 {
		return len(weights) - 1
	}
	n := rng.Intn(total)
	for i, weight := range weights {
		if n < weight {
			return i
		}
		n -= weight
	}
	return len(weights) - 1
}

func randomCaseNumber(rng *rand.Rand) string {
	return fmt.Sprintf("%08d", rng.Intn(100_000_000))
}

func startOfWIBDay(t time.Time) time.Time {
	t = t.In(deadline.Jakarta)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, deadline.Jakarta)
}

func insertReportBatch(ctx context.Context, pool *pgxpool.Pool, batch []*seedReport, pinHash []byte) error {
	if len(batch) == 0 {
		return nil
	}

	placeholders := make([]string, 0, len(batch))
	args := make([]any, 0, len(batch)*15)
	for i, report := range batch {
		base := i * 15
		placeholders = append(placeholders, fmt.Sprintf(
			"($%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d)",
			base+1, base+2, base+3, base+4, base+5, base+6, base+7, base+8,
			base+9, base+10, base+11, base+12, base+13, base+14, base+15,
		))
		args = append(args,
			report.caseNumber, string(pinHash), report.channel, report.status, report.assigned,
			true, caseSeedMarker+" Data uji dashboard.", report.createdAt, report.createdAt,
			report.reviewStart, report.reviewDue, report.examStart, report.examDue,
			report.createdAt, report.createdAt,
		)
	}

	query := `
		INSERT INTO reports
			(case_number, pin_hash, channel, status, assigned_to, reporter_is_victim,
			 chronology, consent_at, received_at, review_started_at, review_due_at,
			 exam_started_at, exam_due_at, created_at, updated_at)
		VALUES ` + strings.Join(placeholders, ",") + `
		ON CONFLICT (case_number) DO NOTHING
		RETURNING id, case_number`

	rows, err := pool.Query(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("buat laporan dummy: %w", err)
	}
	defer rows.Close()

	ids := make(map[string]int64, len(batch))
	for rows.Next() {
		var id int64
		var caseNumber string
		if err := rows.Scan(&id, &caseNumber); err != nil {
			return err
		}
		ids[caseNumber] = id
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, report := range batch {
		report.id = ids[report.caseNumber]
	}
	return nil
}

func insertSeedChildren(
	ctx context.Context,
	pool *pgxpool.Pool,
	reports []*seedReport,
	authorID *int64,
	rng *rand.Rand,
) error {
	if len(reports) == 0 {
		return nil
	}

	if err := insertReporters(ctx, pool, reports); err != nil {
		return err
	}
	if err := insertParties(ctx, pool, reports); err != nil {
		return err
	}
	if err := insertIncidents(ctx, pool, reports); err != nil {
		return err
	}
	if err := insertViolationTypes(ctx, pool, reports); err != nil {
		return err
	}
	if err := insertStatusHistory(ctx, pool, reports); err != nil {
		return err
	}
	if authorID != nil {
		if err := insertConclusions(ctx, pool, reports, *authorID, rng); err != nil {
			return err
		}
	}
	return nil
}

func insertReporters(ctx context.Context, pool *pgxpool.Pool, reports []*seedReport) error {
	rows := make([][]any, 0, len(reports))
	for i, report := range reports {
		rows = append(rows, []any{
			report.id,
			fmt.Sprintf("Pelapor Dummy %d", i+1),
			20,
			"PEREMPUAN",
			report.category,
			"Telkom University",
			report.faculty,
			fmt.Sprintf("Program %d", i%10+1),
			"",
			fmt.Sprintf("pelapor.seed.%s@example.test", report.caseNumber),
		})
	}
	_, err := pool.CopyFrom(ctx, pgx.Identifier{"reporters"},
		[]string{"report_id", "name", "age", "gender", "category", "institution",
			"faculty", "program", "phone", "email"},
		pgx.CopyFromRows(rows))
	if err != nil {
		return fmt.Errorf("buat pelapor dummy: %w", err)
	}
	return nil
}

func insertParties(ctx context.Context, pool *pgxpool.Pool, reports []*seedReport) error {
	rows := make([][]any, 0, len(reports)*2)
	for i, report := range reports {
		rows = append(rows,
			[]any{report.id, "KORBAN", fmt.Sprintf("Korban Dummy %d", i+1), "PEREMPUAN",
				nil, "Telkom University", report.faculty, ""},
			[]any{report.id, "TERLAPOR", fmt.Sprintf("Terlapor Dummy %d", i+1), "LAKI_LAKI",
				report.category, "Telkom University", nil, "REKAN"},
		)
	}
	_, err := pool.CopyFrom(ctx, pgx.Identifier{"parties"},
		[]string{"report_id", "party_type", "name", "gender", "category",
			"institution", "faculty", "relation_to_other"},
		pgx.CopyFromRows(rows))
	if err != nil {
		return fmt.Errorf("buat pihak dummy: %w", err)
	}
	return nil
}

func insertIncidents(ctx context.Context, pool *pgxpool.Pool, reports []*seedReport) error {
	rows := make([][]any, 0, len(reports))
	for _, report := range reports {
		rows = append(rows, []any{
			report.id,
			startOfWIBDay(report.createdAt),
			"Kampus",
			"Kejadian uji seed dashboard.",
		})
	}
	_, err := pool.CopyFrom(ctx, pgx.Identifier{"incidents"},
		[]string{"report_id", "date_start", "location", "description"},
		pgx.CopyFromRows(rows))
	if err != nil {
		return fmt.Errorf("buat kejadian dummy: %w", err)
	}
	return nil
}

func insertViolationTypes(ctx context.Context, pool *pgxpool.Pool, reports []*seedReport) error {
	rows := make([][]any, 0, len(reports))
	for _, report := range reports {
		rows = append(rows, []any{report.id, report.violationID})
	}
	_, err := pool.CopyFrom(ctx, pgx.Identifier{"report_violations"},
		[]string{"report_id", "violation_id"},
		pgx.CopyFromRows(rows))
	if err != nil {
		return fmt.Errorf("buat jenis dugaan dummy: %w", err)
	}
	return nil
}

func insertStatusHistory(ctx context.Context, pool *pgxpool.Pool, reports []*seedReport) error {
	rows := make([][]any, 0, len(reports)*3)
	for _, report := range reports {
		for _, transition := range report.history {
			var from any
			if transition.from != "" {
				from = transition.from
			}
			rows = append(rows, []any{report.id, from, transition.to, nil, transition.at})
		}
	}
	_, err := pool.CopyFrom(ctx, pgx.Identifier{"status_history"},
		[]string{"report_id", "from_status", "to_status", "changed_by", "changed_at"},
		pgx.CopyFromRows(rows))
	if err != nil {
		return fmt.Errorf("buat riwayat status dummy: %w", err)
	}
	return nil
}

func insertConclusions(
	ctx context.Context,
	pool *pgxpool.Pool,
	reports []*seedReport,
	authorID int64,
	rng *rand.Rand,
) error {
	candidates := make([]*seedReport, 0, len(reports))
	for _, report := range reports {
		if report.conclusion != "" {
			candidates = append(candidates, report)
		}
	}
	if len(candidates) == 0 {
		return nil
	}

	conclusionIDs := make(map[int64]int64, len(candidates))
	for start := 0; start < len(candidates); start += caseChunkSize {
		end := start + caseChunkSize
		if end > len(candidates) {
			end = len(candidates)
		}
		if err := insertConclusionChunk(ctx, pool, candidates[start:end], authorID, conclusionIDs); err != nil {
			return err
		}
	}

	return insertRecommendations(ctx, pool, candidates, conclusionIDs, rng)
}

func insertConclusionChunk(
	ctx context.Context,
	pool *pgxpool.Pool,
	chunk []*seedReport,
	authorID int64,
	out map[int64]int64,
) error {
	placeholders := make([]string, 0, len(chunk))
	args := make([]any, 0, len(chunk)*4)
	for i, report := range chunk {
		base := i * 4
		placeholders = append(placeholders, fmt.Sprintf(
			"($%d::bigint,$%d::varchar,$%d::text,$%d::timestamptz)",
			base+1, base+2, base+3, base+4,
		))
		submittedAt := report.history[len(report.history)-1].at
		args = append(args, report.id, report.conclusion, "Kesimpulan uji seed dashboard.", submittedAt)
	}

	query := `
		INSERT INTO conclusions (report_id, result, summary, submission_status, submitted_at, created_by)
		SELECT v.report_id, v.result, v.summary, 'DIAJUKAN', v.submitted_at, $` + fmt.Sprint(len(args)+1) + `
		FROM (VALUES ` + strings.Join(placeholders, ",") + `)
			AS v(report_id, result, summary, submitted_at)
		RETURNING id, report_id`
	args = append(args, authorID)

	rows, err := pool.Query(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("buat kesimpulan dummy: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var id, reportID int64
		if err := rows.Scan(&id, &reportID); err != nil {
			return err
		}
		out[reportID] = id
	}
	return rows.Err()
}

func insertRecommendations(
	ctx context.Context,
	pool *pgxpool.Pool,
	reports []*seedReport,
	conclusionIDs map[int64]int64,
	rng *rand.Rand,
) error {
	rows := make([][]any, 0, len(reports))
	for _, report := range reports {
		if report.severity == "" {
			continue
		}
		conclusionID, ok := conclusionIDs[report.id]
		if !ok {
			continue
		}
		rows = append(rows, []any{
			conclusionID,
			seedRecommendationCategories[rng.Intn(len(seedRecommendationCategories))],
			report.severity,
			"Rekomendasi uji seed dashboard.",
		})
	}
	if len(rows) == 0 {
		return nil
	}
	_, err := pool.CopyFrom(ctx, pgx.Identifier{"recommendations"},
		[]string{"conclusion_id", "category", "severity", "description"},
		pgx.CopyFromRows(rows))
	if err != nil {
		return fmt.Errorf("buat rekomendasi dummy: %w", err)
	}
	return nil
}
