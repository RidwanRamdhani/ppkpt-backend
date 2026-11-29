package dashboard

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"time"

	"github.com/RidwanRamdhani/ppkpt-backend/internal/auth"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/platform/httpx"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/workflow"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Actor adalah petugas yang memanggil endpoint dashboard.
type Actor struct {
	UserID int64
	Role   string
}

const (
	defaultWarnReviewDays = 2
	defaultWarnExamDays   = 7
)

// Options mengatur ambang peringatan tenggat yang dipakai indikator dashboard
// (FR-44). Nilai <= 0 diganti default.
type Options struct {
	WarnReviewDays int
	WarnExamDays   int
}

// Service menyediakan agregat dashboard. Seluruh operasinya hanya membaca data;
// perubahan status tetap menjadi tanggung jawab modul workflow.
type Service struct {
	pool           *pgxpool.Pool
	logger         *slog.Logger
	warnReviewDays int
	warnExamDays   int
}

// NewService membuat layanan dashboard. logger boleh nil.
func NewService(pool *pgxpool.Pool, logger *slog.Logger, opts Options) *Service {
	if logger == nil {
		logger = slog.Default()
	}
	if opts.WarnReviewDays <= 0 {
		opts.WarnReviewDays = defaultWarnReviewDays
	}
	if opts.WarnExamDays <= 0 {
		opts.WarnExamDays = defaultWarnExamDays
	}
	return &Service{
		pool:           pool,
		logger:         logger,
		warnReviewDays: opts.WarnReviewDays,
		warnExamDays:   opts.WarnExamDays,
	}
}

// Summary mengembalikan ringkasan kasus per status dan tren bulanan (FR-42).
func (s *Service) Summary(ctx context.Context, actor Actor, f Filter) (SummaryResponse, error) {
	if !canViewDashboard(actor.Role) {
		return SummaryResponse{}, httpx.ErrForbidden()
	}

	resp := SummaryResponse{
		Period:       f.periodView(),
		ByStatus:     []Bucket{},
		MonthlyTrend: []MonthBucket{},
	}

	if err := s.pool.QueryRow(ctx, totalCasesSQL, f.From, f.To).Scan(&resp.TotalCases); err != nil {
		return SummaryResponse{}, fmt.Errorf("dashboard: total kasus: %w", err)
	}

	statusCounts, err := s.queryCounts(ctx, statusCountsSQL, f.From, f.To)
	if err != nil {
		return SummaryResponse{}, fmt.Errorf("dashboard: jumlah per status: %w", err)
	}
	resp.ByStatus = statusBuckets(statusCounts)

	trend, err := s.monthlyTrend(ctx, f)
	if err != nil {
		return SummaryResponse{}, err
	}
	resp.MonthlyTrend = trend
	return resp, nil
}

// Distribution mengembalikan distribusi kasus per dimensi (FR-43) serta
// indikator tenggat dan rata-rata lama tahap (FR-44).
func (s *Service) Distribution(ctx context.Context, actor Actor, f Filter) (DistributionResponse, error) {
	if !canViewDashboard(actor.Role) {
		return DistributionResponse{}, httpx.ErrForbidden()
	}

	resp := DistributionResponse{
		Period:             f.periodView(),
		ByViolationType:    []Bucket{},
		ByStatus:           []Bucket{},
		ByChannel:          []Bucket{},
		ByFaculty:          []Bucket{},
		ByReportedCategory: []Bucket{},
		BySanctionSeverity: []Bucket{},
		AverageStageDays:   []StageDuration{},
	}

	var err error
	if resp.ByViolationType, err = s.queryBuckets(ctx, violationDistributionSQL, f.From, f.To); err != nil {
		return DistributionResponse{}, fmt.Errorf("dashboard: distribusi jenis dugaan: %w", err)
	}
	if resp.ByChannel, err = s.queryBuckets(ctx, channelDistributionSQL, f.From, f.To); err != nil {
		return DistributionResponse{}, fmt.Errorf("dashboard: distribusi kanal: %w", err)
	}
	if resp.ByFaculty, err = s.queryBuckets(ctx, facultyDistributionSQL, f.From, f.To); err != nil {
		return DistributionResponse{}, fmt.Errorf("dashboard: distribusi fakultas: %w", err)
	}
	if resp.ByReportedCategory, err = s.queryBuckets(ctx, reportedCategoryDistributionSQL, f.From, f.To); err != nil {
		return DistributionResponse{}, fmt.Errorf("dashboard: distribusi kategori terlapor: %w", err)
	}
	if resp.BySanctionSeverity, err = s.queryBuckets(ctx, sanctionSeverityDistributionSQL, f.From, f.To); err != nil {
		return DistributionResponse{}, fmt.Errorf("dashboard: distribusi tingkat sanksi: %w", err)
	}

	statusCounts, err := s.queryCounts(ctx, statusCountsSQL, f.From, f.To)
	if err != nil {
		return DistributionResponse{}, fmt.Errorf("dashboard: distribusi status: %w", err)
	}
	resp.ByStatus = statusBuckets(statusCounts)

	if resp.Deadlines, err = s.deadlines(ctx); err != nil {
		return DistributionResponse{}, fmt.Errorf("dashboard: indikator tenggat: %w", err)
	}
	if resp.AverageStageDays, err = s.stageDurations(ctx, f); err != nil {
		return DistributionResponse{}, fmt.Errorf("dashboard: rata-rata lama tahap: %w", err)
	}
	return resp, nil
}

// Workload mengembalikan beban kasus aktif per anggota Satgas dan milik
// pemanggil. Endpoint ini hanya untuk Satgas (D36).
func (s *Service) Workload(ctx context.Context, actor Actor) (WorkloadResponse, error) {
	if actor.Role != auth.RoleSatgas {
		return WorkloadResponse{}, httpx.ErrForbidden()
	}

	resp := WorkloadResponse{
		Me:        WorkloadSelf{UserID: actor.UserID},
		ByOfficer: []OfficerLoad{},
	}
	if err := s.pool.QueryRow(ctx, ownWorkloadSQL, actor.UserID).Scan(&resp.Me.ActiveCases); err != nil {
		return WorkloadResponse{}, fmt.Errorf("dashboard: beban kasus pribadi: %w", err)
	}

	rows, err := s.pool.Query(ctx, officerWorkloadSQL)
	if err != nil {
		return WorkloadResponse{}, fmt.Errorf("dashboard: beban kasus per petugas: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var load OfficerLoad
		if err := rows.Scan(&load.OfficerID, &load.OfficerName, &load.ActiveCases); err != nil {
			return WorkloadResponse{}, fmt.Errorf("dashboard: baca beban petugas: %w", err)
		}
		resp.ByOfficer = append(resp.ByOfficer, load)
	}
	if err := rows.Err(); err != nil {
		return WorkloadResponse{}, fmt.Errorf("dashboard: iterasi beban petugas: %w", err)
	}
	return resp, nil
}

// queryBuckets menjalankan kueri dua kolom (label, jumlah) dan
// mempertahankan urutan yang sudah ditetapkan kueri.
func (s *Service) queryBuckets(ctx context.Context, query string, from, to time.Time) ([]Bucket, error) {
	rows, err := s.pool.Query(ctx, query, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	buckets := make([]Bucket, 0)
	for rows.Next() {
		var bucket Bucket
		if err := rows.Scan(&bucket.Label, &bucket.Count); err != nil {
			return nil, err
		}
		buckets = append(buckets, bucket)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return buckets, nil
}

// queryCounts membaca agregat ke map label->jumlah untuk dimensi yang perlu
// diisi nilai nol (status, tren bulanan).
func (s *Service) queryCounts(ctx context.Context, query string, from, to time.Time) (map[string]int64, error) {
	rows, err := s.pool.Query(ctx, query, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	counts := make(map[string]int64)
	for rows.Next() {
		var label string
		var count int64
		if err := rows.Scan(&label, &count); err != nil {
			return nil, err
		}
		counts[label] = count
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return counts, nil
}

// deadlines menghitung kasus terbuka yang mendekati/melewati tenggat (FR-44).
func (s *Service) deadlines(ctx context.Context) (DeadlinesView, error) {
	var view DeadlinesView
	err := s.pool.QueryRow(ctx, deadlineSummarySQL, s.warnReviewDays, s.warnExamDays).Scan(
		&view.Review.Overdue,
		&view.Review.Approaching,
		&view.Exam.Overdue,
		&view.Exam.Approaching,
	)
	if err != nil {
		return DeadlinesView{}, err
	}
	return view, nil
}

// stageDurations menghitung rata-rata lama tiap tahap untuk kasus pada
// periode terpilih, lalu mengurutkannya sesuai urutan status kanonik.
func (s *Service) stageDurations(ctx context.Context, f Filter) ([]StageDuration, error) {
	rows, err := s.pool.Query(ctx, stageDurationSQL, f.From, f.To)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	durations := make([]StageDuration, 0, len(statusOrder))
	for rows.Next() {
		var duration StageDuration
		if err := rows.Scan(&duration.Stage, &duration.AverageDays); err != nil {
			return nil, err
		}
		durations = append(durations, duration)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	sort.SliceStable(durations, func(i, j int) bool {
		return statusRank(durations[i].Stage) < statusRank(durations[j].Stage)
	})
	return durations, nil
}

// statusRank mengembalikan posisi status pada urutan kanonik; status tak
// dikenal diletakkan paling akhir.
func statusRank(label string) int {
	for i, status := range statusOrder {
		if string(status) == label {
			return i
		}
	}
	return len(statusOrder)
}

// monthlyTrend mengisi bulan yang tidak memiliki kasus dengan nol agar grafik
// frontend tetap utuh sepanjang periode.
func (s *Service) monthlyTrend(ctx context.Context, f Filter) ([]MonthBucket, error) {
	counts, err := s.queryCounts(ctx, monthlyTrendSQL, f.From, f.To)
	if err != nil {
		return nil, fmt.Errorf("dashboard: tren bulanan: %w", err)
	}

	labels := monthLabels(f.From, f.To)
	trend := make([]MonthBucket, 0, len(labels))
	for _, label := range labels {
		trend = append(trend, MonthBucket{Month: label, Count: counts[label]})
	}
	return trend, nil
}

// statusOrder adalah urutan kanonik status agar respons stabil dan mudah
// dipetakan frontend, termasuk status yang jumlahnya nol.
var statusOrder = []workflow.Status{
	workflow.Dilaporkan,
	workflow.PerluDilengkapi,
	workflow.Penelaahan,
	workflow.Pemeriksaan,
	workflow.Rekomendasi,
	workflow.Keputusan,
	workflow.Pemantauan,
	workflow.Selesai,
}

// statusBuckets membangun daftar status lengkap sesuai urutan kanonik.
func statusBuckets(counts map[string]int64) []Bucket {
	buckets := make([]Bucket, 0, len(statusOrder))
	for _, status := range statusOrder {
		buckets = append(buckets, Bucket{Label: string(status), Count: counts[string(status)]})
	}
	return buckets
}

// monthLabels membangun label YYYY-MM untuk setiap bulan dalam [from, to).
func monthLabels(from, to time.Time) []string {
	if !from.Before(to) {
		return nil
	}
	labels := make([]string, 0, 12)
	for t := from; t.Before(to); t = t.AddDate(0, 1, 0) {
		labels = append(labels, t.Format("2006-01"))
	}
	return labels
}

// canViewDashboard melaporkan apakah role boleh membaca agregat dashboard.
func canViewDashboard(role string) bool {
	return role == auth.RoleSatgas || role == auth.RolePejabat
}
