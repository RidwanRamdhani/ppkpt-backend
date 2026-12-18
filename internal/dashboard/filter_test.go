package dashboard

import (
	"net/url"
	"testing"
	"time"

	"github.com/RidwanRamdhani/ppkpt-backend/internal/deadline"
)

func wibTime(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 0, 0, 0, 0, deadline.Jakarta)
}

func TestParseFilter_DefaultPeriodeBerjalan(t *testing.T) {
	now := time.Date(2026, time.November, 15, 10, 30, 0, 0, deadline.Jakarta)

	f, appErr := ParseFilter(url.Values{}, now)
	if appErr != nil {
		t.Fatalf("ParseFilter: %v", appErr)
	}
	if f.Kind != PeriodMonth || f.Year != 2026 || f.Month != 11 {
		t.Fatalf("filter = %+v, ingin month 2026-11", f)
	}
	if !f.From.Equal(wibTime(2026, time.November, 1)) {
		t.Errorf("From = %v, ingin 2026-11-01 WIB", f.From)
	}
	if !f.To.Equal(wibTime(2026, time.December, 1)) {
		t.Errorf("To = %v, ingin 2026-12-01 WIB", f.To)
	}
}

func TestParseFilter_RentangPerPeriode(t *testing.T) {
	now := time.Date(2026, time.November, 15, 10, 30, 0, 0, deadline.Jakarta)

	tests := []struct {
		name     string
		query    url.Values
		wantKind PeriodKind
		wantYear int
		wantFrom time.Time
		wantTo   time.Time
	}{
		{
			name:     "bulan",
			query:    url.Values{"period": {"month"}, "year": {"2026"}, "month": {"3"}},
			wantKind: PeriodMonth,
			wantYear: 2026,
			wantFrom: wibTime(2026, time.March, 1),
			wantTo:   wibTime(2026, time.April, 1),
		},
		{
			name:     "semester 1",
			query:    url.Values{"period": {"semester"}, "year": {"2026"}, "semester": {"1"}},
			wantKind: PeriodSemester,
			wantYear: 2026,
			wantFrom: wibTime(2026, time.January, 1),
			wantTo:   wibTime(2026, time.July, 1),
		},
		{
			name:     "semester 2",
			query:    url.Values{"period": {"semester"}, "year": {"2026"}, "semester": {"2"}},
			wantKind: PeriodSemester,
			wantYear: 2026,
			wantFrom: wibTime(2026, time.July, 1),
			wantTo:   wibTime(2027, time.January, 1),
		},
		{
			name:     "tahun",
			query:    url.Values{"period": {"year"}, "year": {"2025"}},
			wantKind: PeriodYear,
			wantYear: 2025,
			wantFrom: wibTime(2025, time.January, 1),
			wantTo:   wibTime(2026, time.January, 1),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f, appErr := ParseFilter(tc.query, now)
			if appErr != nil {
				t.Fatalf("ParseFilter: %v", appErr)
			}
			if f.Kind != tc.wantKind || f.Year != tc.wantYear {
				t.Fatalf("filter = %+v, ingin %s %d", f, tc.wantKind, tc.wantYear)
			}
			if !f.From.Equal(tc.wantFrom) || !f.To.Equal(tc.wantTo) {
				t.Fatalf("rentang = [%v, %v), ingin [%v, %v)", f.From, f.To, tc.wantFrom, tc.wantTo)
			}
		})
	}
}

func TestParseFilter_DefaultSemesterMengikutiBulanBerjalan(t *testing.T) {
	tests := []struct {
		name string
		now  time.Time
		want int
	}{
		{"Februari", time.Date(2026, time.February, 1, 0, 0, 0, 0, deadline.Jakarta), 1},
		{"Juni", time.Date(2026, time.June, 30, 0, 0, 0, 0, deadline.Jakarta), 1},
		{"Juli", time.Date(2026, time.July, 1, 0, 0, 0, 0, deadline.Jakarta), 2},
		{"Desember", time.Date(2026, time.December, 31, 0, 0, 0, 0, deadline.Jakarta), 2},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			f, appErr := ParseFilter(url.Values{"period": {"semester"}}, tc.now)
			if appErr != nil {
				t.Fatalf("ParseFilter: %v", appErr)
			}
			if f.Semester != tc.want {
				t.Fatalf("semester = %d, ingin %d", f.Semester, tc.want)
			}
		})
	}
}

func TestParseFilter_DefaultMemakaiBatasHariWIB(t *testing.T) {
	// 31 Des 2026 20:00 UTC = 1 Jan 2027 03:00 WIB.
	now := time.Date(2026, time.December, 31, 20, 0, 0, 0, time.UTC)

	f, appErr := ParseFilter(url.Values{}, now)
	if appErr != nil {
		t.Fatalf("ParseFilter: %v", appErr)
	}
	if f.Year != 2027 || f.Month != 1 {
		t.Fatalf("filter = %+v, ingin Januari 2027", f)
	}
	if !f.From.Equal(wibTime(2027, time.January, 1)) {
		t.Errorf("From = %v, ingin 2027-01-01 WIB", f.From)
	}
}

func TestParseFilter_MenolakNilaiTidakValid(t *testing.T) {
	now := time.Date(2026, time.November, 15, 10, 30, 0, 0, deadline.Jakarta)

	tests := []struct {
		name  string
		query url.Values
		field string
	}{
		{"period", url.Values{"period": {"week"}}, "period"},
		{"month", url.Values{"month": {"13"}}, "month"},
		{"semester", url.Values{"semester": {"3"}}, "semester"},
		{"year huruf", url.Values{"year": {"dua ribu"}}, "year"},
		{"year terlalu kecil", url.Values{"year": {"1999"}}, "year"},
		{"year masa depan", url.Values{"year": {"2027"}}, "year"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, appErr := ParseFilter(tc.query, now)
			if appErr == nil {
				t.Fatal("ingin error validasi")
			}
			if _, ok := appErr.Fields[tc.field]; !ok {
				t.Fatalf("fields = %v, ingin memuat %q", appErr.Fields, tc.field)
			}
		})
	}
}

func TestMonthLabels(t *testing.T) {
	got := monthLabels(wibTime(2026, time.November, 1), wibTime(2027, time.February, 1))
	want := []string{"2026-11", "2026-12", "2027-01"}
	if len(got) != len(want) {
		t.Fatalf("labels = %v, ingin %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("labels = %v, ingin %v", got, want)
		}
	}
}
