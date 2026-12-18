package dashboard

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/RidwanRamdhani/ppkpt-backend/internal/deadline"
)

// forbiddenAggregateKeys adalah kunci yang tidak boleh muncul pada respons
// agregat dashboard (FR-45, D8): identitas kasus, identitas pihak/pelapor, dan
// isi laporan. Test ini adalah jaring pengaman agar penambahan field di masa
// depan tidak diam-diam membocorkan data kasus.
var forbiddenAggregateKeys = map[string]struct{}{
	"id":                     {},
	"case_id":                {},
	"case_number":            {},
	"report_id":              {},
	"name":                   {},
	"reporter":               {},
	"reporters":              {},
	"party":                  {},
	"parties":                {},
	"victim":                 {},
	"accused":                {},
	"chronology":             {},
	"additional_description": {},
	"phone":                  {},
	"email":                  {},
	"id_number":              {},
}

func collectJSONKeys(t *testing.T, value any, keys map[string]struct{}) {
	t.Helper()
	switch typed := value.(type) {
	case map[string]any:
		for key, child := range typed {
			keys[key] = struct{}{}
			collectJSONKeys(t, child, keys)
		}
	case []any:
		for _, child := range typed {
			collectJSONKeys(t, child, keys)
		}
	}
}

func marshalKeys(t *testing.T, value any) map[string]struct{} {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var decoded any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	keys := make(map[string]struct{})
	collectJSONKeys(t, decoded, keys)
	return keys
}

func assertAggregateOnly(t *testing.T, keys map[string]struct{}) {
	t.Helper()
	for key := range keys {
		if _, forbidden := forbiddenAggregateKeys[key]; forbidden {
			t.Errorf("respons agregat memuat kunci terlarang %q", key)
		}
	}
}

func samplePeriod() PeriodView {
	month := 3
	return PeriodView{
		Kind:  string(PeriodMonth),
		Year:  2026,
		Month: &month,
		From:  time.Date(2026, time.March, 1, 0, 0, 0, 0, deadline.Jakarta),
		To:    time.Date(2026, time.April, 1, 0, 0, 0, 0, deadline.Jakarta),
	}
}

func TestAggregateGuard_SummaryHanyaLabelDanAngka(t *testing.T) {
	resp := SummaryResponse{
		Period:     samplePeriod(),
		TotalCases: 5,
		ByStatus:   []Bucket{{Label: "DILAPORKAN", Count: 2}},
		MonthlyTrend: []MonthBucket{
			{Month: "2026-03", Count: 5},
		},
	}

	keys := marshalKeys(t, resp)
	assertAggregateOnly(t, keys)

	for _, required := range []string{"period", "total_cases", "by_status", "monthly_trend", "label", "count"} {
		if _, ok := keys[required]; !ok {
			t.Errorf("respons kehilangan kunci %q", required)
		}
	}
}

func TestAggregateGuard_DistributionHanyaLabelDanAngka(t *testing.T) {
	resp := DistributionResponse{
		Period:             samplePeriod(),
		ByViolationType:    []Bucket{{Label: "PERUNDUNGAN", Count: 3}},
		ByStatus:           []Bucket{{Label: "SELESAI", Count: 1}},
		ByChannel:          []Bucket{{Label: "PORTAL", Count: 2}},
		ByFaculty:          []Bucket{{Label: "FRI", Count: 3}},
		ByReportedCategory: []Bucket{{Label: "MAHASISWA", Count: 3}},
		BySanctionSeverity: []Bucket{{Label: "SEDANG", Count: 1}},
		Deadlines: DeadlinesView{
			Review: DeadlineBreakdown{Approaching: 1, Overdue: 2},
			Exam:   DeadlineBreakdown{Approaching: 3, Overdue: 0},
		},
		AverageStageDays: []StageDuration{{Stage: "PENELAAHAN", AverageDays: 4.25}},
	}

	keys := marshalKeys(t, resp)
	assertAggregateOnly(t, keys)

	for _, required := range []string{
		"by_violation_type", "by_status", "by_channel", "by_faculty",
		"by_reported_category", "by_sanction_severity",
		"deadlines", "review", "exam", "approaching", "overdue",
		"average_stage_days", "stage", "average_days",
	} {
		if _, ok := keys[required]; !ok {
			t.Errorf("respons kehilangan kunci %q", required)
		}
	}
}
