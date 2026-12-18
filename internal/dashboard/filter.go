// Package dashboard mengimplementasikan Modul Dashboard (M08): ringkasan
// agregat, distribusi kasus, dan beban kerja Satgas.
//
// Sesuai keputusan D8, endpoint dashboard murni agregat: respons hanya memuat
// label dan angka, tanpa kode tiket, nama pihak, atau identitas kasus (FR-45).
// Daftar kasus yang perlu tindakan segera tetap diambil dari
// GET /api/cases?needs_action=true.
package dashboard

import (
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/RidwanRamdhani/ppkpt-backend/internal/deadline"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/platform/httpx"
)

// PeriodKind adalah jenis rentang waktu dashboard.
type PeriodKind string

const (
	// PeriodMonth adalah satu bulan kalender.
	PeriodMonth PeriodKind = "month"
	// PeriodSemester adalah enam bulan: semester 1 Jan–Jun, semester 2 Jul–Des.
	PeriodSemester PeriodKind = "semester"
	// PeriodYear adalah satu tahun kalender.
	PeriodYear PeriodKind = "year"
)

// minYear membatasi tahun yang masuk akal agar salah ketik tidak menghasilkan
// query besar tanpa hasil.
const minYear = 2000

// Filter adalah parameter GET /api/dashboard/* yang sudah divalidasi.
// From/To membentuk rentang setengah-terbuka [From, To) pada zona WIB agar
// perhitungan di batas bulan/tahun tidak ganda.
type Filter struct {
	Kind     PeriodKind
	Year     int
	Month    int // 1..12, hanya diisi untuk PeriodMonth
	Semester int // 1..2, hanya diisi untuk PeriodSemester
	From     time.Time
	To       time.Time
}

// ParseFilter memvalidasi query param dashboard. Nilai kosong memakai periode
// berjalan menurut WIB. Semua kesalahan dikumpulkan ke Fields agar frontend
// dapat menandai isian yang salah (422).
func ParseFilter(values url.Values, now time.Time) (Filter, *httpx.AppError) {
	nowWIB := now.In(deadline.Jakarta)
	fields := make(map[string]string)

	kind := PeriodMonth
	if raw := strings.ToLower(strings.TrimSpace(values.Get("period"))); raw != "" {
		switch PeriodKind(raw) {
		case PeriodMonth, PeriodSemester, PeriodYear:
			kind = PeriodKind(raw)
		default:
			fields["period"] = "Nilai period harus month, semester, atau year."
		}
	}

	year := nowWIB.Year()
	if raw := strings.TrimSpace(values.Get("year")); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < minYear || v > nowWIB.Year() {
			fields["year"] = "Tahun harus bilangan bulat antara 2000 dan tahun berjalan."
		} else {
			year = v
		}
	}

	month := int(nowWIB.Month())
	if raw := strings.TrimSpace(values.Get("month")); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 1 || v > 12 {
			fields["month"] = "Bulan harus bilangan bulat 1 sampai 12."
		} else {
			month = v
		}
	}

	semester := 1
	if nowWIB.Month() > 6 {
		semester = 2
	}
	if raw := strings.TrimSpace(values.Get("semester")); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 1 || v > 2 {
			fields["semester"] = "Semester harus 1 (Jan–Jun) atau 2 (Jul–Des)."
		} else {
			semester = v
		}
	}

	if len(fields) > 0 {
		appErr := httpx.ErrValidation("Parameter dashboard tidak valid.")
		appErr.Fields = fields
		return Filter{}, appErr
	}

	f := Filter{Kind: kind, Year: year}
	switch kind {
	case PeriodMonth:
		f.Month = month
	case PeriodSemester:
		f.Semester = semester
	}
	f.From, f.To = periodRange(kind, year, month, semester)
	return f, nil
}

// periodRange mengembalikan rentang [from, to) untuk jenis periode tertentu.
func periodRange(kind PeriodKind, year, month, semester int) (time.Time, time.Time) {
	startMonth := time.Month(month)
	length := 1

	switch kind {
	case PeriodSemester:
		startMonth = time.January
		if semester == 2 {
			startMonth = time.July
		}
		length = 6
	case PeriodYear:
		startMonth = time.January
		length = 12
	}

	from := time.Date(year, startMonth, 1, 0, 0, 0, 0, deadline.Jakarta)
	return from, from.AddDate(0, length, 0)
}
