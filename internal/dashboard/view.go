package dashboard

import "time"

// PeriodView adalah rentang waktu yang dipakai dashboard. From/To dalam WIB
// dan membentuk rentang setengah-terbuka [From, To).
type PeriodView struct {
	Kind     string    `json:"kind"`
	Year     int       `json:"year"`
	Month    *int      `json:"month,omitempty"`
	Semester *int      `json:"semester,omitempty"`
	From     time.Time `json:"from"`
	To       time.Time `json:"to"`
}

// Bucket adalah satu kategori agregat: label dan jumlah kasus. Bucket tidak
// pernah memuat identitas kasus atau pihak (FR-45).
type Bucket struct {
	Label string `json:"label"`
	Count int64  `json:"count"`
}

// MonthBucket adalah jumlah kasus pada satu bulan, format YYYY-MM.
type MonthBucket struct {
	Month string `json:"month"`
	Count int64  `json:"count"`
}

// SummaryResponse adalah respons GET /api/dashboard/summary (FR-42).
// Hanya berisi label dan angka.
type SummaryResponse struct {
	Period       PeriodView    `json:"period"`
	TotalCases   int64         `json:"total_cases"`
	ByStatus     []Bucket      `json:"by_status"`
	MonthlyTrend []MonthBucket `json:"monthly_trend"`
}

// DistributionResponse adalah respons GET /api/dashboard/distribution (FR-43).
// Dimensi multi-nilai memakai COUNT(DISTINCT report_id), sehingga jumlah antar
// kategori dapat melebihi TotalCases pada periode yang sama.
type DistributionResponse struct {
	Period             PeriodView      `json:"period"`
	ByViolationType    []Bucket        `json:"by_violation_type"`
	ByStatus           []Bucket        `json:"by_status"`
	ByChannel          []Bucket        `json:"by_channel"`
	ByFaculty          []Bucket        `json:"by_faculty"`
	ByReportedCategory []Bucket        `json:"by_reported_category"`
	BySanctionSeverity []Bucket        `json:"by_sanction_severity"`
	Deadlines          DeadlinesView   `json:"deadlines"`
	AverageStageDays   []StageDuration `json:"average_stage_days"`
}

// DeadlineBreakdown adalah jumlah kasus terbuka yang mendekati atau melewati
// tenggat pada satu tahap (FR-44).
type DeadlineBreakdown struct {
	Approaching int64 `json:"approaching"`
	Overdue     int64 `json:"overdue"`
}

// DeadlinesView merangkum indikator tenggat tahap penelaahan dan pemeriksaan.
// Indikator menggambarkan kondisi saat ini dan tidak difilter periode, sama
// seperti penanda tenggat pada daftar kasus.
type DeadlinesView struct {
	Review DeadlineBreakdown `json:"review"`
	Exam   DeadlineBreakdown `json:"exam"`
}

// StageDuration adalah rata-rata lama satu tahap dalam hari kalender untuk
// kasus yang dibuat pada periode terpilih. Hanya tahap yang sudah selesai
// (memiliki transisi berikutnya) yang dihitung.
type StageDuration struct {
	Stage       string  `json:"stage"`
	AverageDays float64 `json:"average_days"`
}

// WorkloadSelf adalah beban kasus aktif milik pemanggil.
type WorkloadSelf struct {
	UserID      int64 `json:"user_id"`
	ActiveCases int64 `json:"active_cases"`
}

// OfficerLoad adalah beban kasus aktif per anggota Satgas. Nama yang muncul
// adalah nama petugas, bukan nama pihak kasus, sehingga tetap aman menurut
// FR-45 (lihat D8/D36).
type OfficerLoad struct {
	OfficerID   int64  `json:"officer_id"`
	OfficerName string `json:"officer_name"`
	ActiveCases int64  `json:"active_cases"`
}

// WorkloadResponse adalah respons GET /api/dashboard/workload (Satgas saja).
type WorkloadResponse struct {
	Me        WorkloadSelf  `json:"me"`
	ByOfficer []OfficerLoad `json:"by_officer"`
}

// periodView membangun metadata periode dari filter yang sudah divalidasi.
func (f Filter) periodView() PeriodView {
	v := PeriodView{Kind: string(f.Kind), Year: f.Year, From: f.From, To: f.To}
	switch f.Kind {
	case PeriodMonth:
		month := f.Month
		v.Month = &month
	case PeriodSemester:
		semester := f.Semester
		v.Semester = &semester
	}
	return v
}
