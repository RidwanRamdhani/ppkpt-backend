package decision

import (
	"strings"
	"testing"
	"time"

	"github.com/RidwanRamdhani/ppkpt-backend/internal/deadline"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/platform/httpx"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/workflow"
)

func fixedNow() time.Time {
	return time.Date(2026, 11, 28, 15, 30, 0, 0, deadline.Jakarta)
}

func validConclusion() ConclusionRequest {
	return ConclusionRequest{
		Summary: "Perbuatan terbukti berdasarkan keterangan saksi dan BAI.",
		Recommendations: []RecommendationRequest{
			{Category: "ADMINISTRATIF", Severity: "SEDANG", Description: "Teguran tertulis"},
		},
	}
}

func TestConclusionValidate(t *testing.T) {
	t.Run("valid dengan rekomendasi", func(t *testing.T) {
		got, appErr := validConclusion().Validate()
		if appErr != nil {
			t.Fatalf("tidak ingin error: %+v", appErr)
		}
		if got.Summary == "" || len(got.Recommendations) != 1 {
			t.Errorf("hasil = %+v", got)
		}
		if got.Recommendations[0].Category != "ADMINISTRATIF" {
			t.Errorf("kategori = %q", got.Recommendations[0].Category)
		}
	})

	t.Run("valid tanpa rekomendasi", func(t *testing.T) {
		req := ConclusionRequest{Summary: "Tidak cukup bukti."}
		got, appErr := req.Validate()
		if appErr != nil {
			t.Fatalf("tidak ingin error: %+v", appErr)
		}
		if len(got.Recommendations) != 0 {
			t.Errorf("rekomendasi = %+v", got.Recommendations)
		}
	})

	// R26: result bukan lagi input klien; nilai apa pun yang dikirim (termasuk
	// yang dulu tidak valid) diabaikan karena hasil diturunkan dari agregat
	// analisis per terlapor di dalam transaksi penyimpanan.
	t.Run("result dari klien diabaikan", func(t *testing.T) {
		req := validConclusion()
		req.Result = "SEBAGIAN"
		if _, appErr := req.Validate(); appErr != nil {
			t.Fatalf("tidak ingin error: %+v", appErr)
		}
	})

	t.Run("valid terbukti dengan followup tingkat kasus", func(t *testing.T) {
		req := ConclusionRequest{
			Summary: "Terbukti.",
			Recommendations: []RecommendationRequest{
				{FollowupID: "R05"},
			},
		}
		got, appErr := req.Validate()
		if appErr != nil {
			t.Fatalf("tidak ingin error: %+v", appErr)
		}
		if len(got.Recommendations) != 1 || got.Recommendations[0].FollowupID != "R05" {
			t.Errorf("rekomendasi = %+v", got.Recommendations)
		}
	})

	t.Run("valid multi rekomendasi campuran", func(t *testing.T) {
		req := ConclusionRequest{
			Summary: "Terbukti.",
			Recommendations: []RecommendationRequest{
				{FollowupID: "R05"},
				{Category: "ADMINISTRATIF", Severity: "SEDANG"},
			},
		}
		got, appErr := req.Validate()
		if appErr != nil {
			t.Fatalf("tidak ingin error: %+v", appErr)
		}
		if len(got.Recommendations) != 2 {
			t.Errorf("rekomendasi = %+v", got.Recommendations)
		}
	})

	tests := []struct {
		name   string
		mutate func(*ConclusionRequest)
		field  string
	}{
		{name: "ringkasan kosong", mutate: func(r *ConclusionRequest) { r.Summary = "  " }, field: "summary"},
		{
			name: "kategori tidak valid",
			mutate: func(r *ConclusionRequest) {
				r.Recommendations[0].Category = "PIDANA"
			},
			field: "recommendations[0].category",
		},
		{
			name: "severity tidak valid",
			mutate: func(r *ConclusionRequest) {
				r.Recommendations[0].Severity = "PARAH"
			},
			field: "recommendations[0].severity",
		},
		{
			name: "followup dan legacy sekaligus",
			mutate: func(r *ConclusionRequest) {
				r.Recommendations[0].FollowupID = "R05"
			},
			field: "recommendations[0].category",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := validConclusion()
			tt.mutate(&req)
			_, appErr := req.Validate()
			if appErr == nil || appErr.Status != 422 {
				t.Fatalf("ingin 422, dapat %+v", appErr)
			}
			if appErr.Fields[tt.field] == "" {
				t.Errorf("tidak ada pesan untuk %q: %+v", tt.field, appErr.Fields)
			}
		})
	}

	t.Run("ringkasan melebihi batas", func(t *testing.T) {
		req := validConclusion()
		req.Summary = strings.Repeat("a", maxConclusionSummaryRunes+1)
		_, appErr := req.Validate()
		if appErr == nil || appErr.Fields["summary"] == "" {
			t.Fatalf("ingin error summary, dapat %+v", appErr)
		}
	})
}

func TestValidateConclusionForResult(t *testing.T) {
	recs := []RecommendationInput{{FollowupID: "R05"}}

	t.Run("terbukti dengan rekomendasi", func(t *testing.T) {
		if appErr := validateConclusionForResult(conclusionTerbukti, recs); appErr != nil {
			t.Fatalf("tidak ingin error: %+v", appErr)
		}
	})

	t.Run("terbukti tanpa rekomendasi ditolak", func(t *testing.T) {
		appErr := validateConclusionForResult(conclusionTerbukti, nil)
		if appErr == nil || appErr.Status != 422 {
			t.Fatalf("ingin 422, dapat %+v", appErr)
		}
		if appErr.Fields["recommendations"] == "" {
			t.Errorf("tidak ada pesan recommendations: %+v", appErr.Fields)
		}
	})

	// R24: TIDAK_TERBUKTI tidak memiliki followup tingkat kasus (pemulihan
	// terlapor R01–R03 dicatat pada analisis per terlapor).
	t.Run("tidak terbukti tanpa rekomendasi sah", func(t *testing.T) {
		if appErr := validateConclusionForResult(conclusionTidakTerbukti, nil); appErr != nil {
			t.Fatalf("tidak ingin error: %+v", appErr)
		}
	})
}

func validDecision() DecisionRequest {
	return DecisionRequest{
		DecisionType:   "SANKSI",
		SanctionDetail: "Teguran tertulis dan pembinaan",
		DecidedAt:      "2026-11-28",
	}
}

func TestDecisionValidate(t *testing.T) {
	now := fixedNow()

	t.Run("valid sanksi", func(t *testing.T) {
		got, appErr := validDecision().Validate(now)
		if appErr != nil {
			t.Fatalf("tidak ingin error: %+v", appErr)
		}
		if got.DecisionType != "SANKSI" || got.SanctionDetail == "" {
			t.Errorf("hasil = %+v", got)
		}
		if got.DecidedAt.Format(dateLayout) != "2026-11-28" {
			t.Errorf("tanggal = %v", got.DecidedAt)
		}
	})

	t.Run("tidak terbukti mengabaikan rincian sanksi", func(t *testing.T) {
		got, appErr := DecisionRequest{
			DecisionType:   "TIDAK_TERBUKTI",
			SanctionDetail: "seharusnya diabaikan",
			DecidedAt:      "2026-11-27",
		}.Validate(now)
		if appErr != nil {
			t.Fatalf("tidak ingin error: %+v", appErr)
		}
		if got.SanctionDetail != "" {
			t.Errorf("rincian sanksi = %q, ingin kosong", got.SanctionDetail)
		}
	})

	tests := []struct {
		name   string
		mutate func(*DecisionRequest)
		field  string
	}{
		{name: "jenis kosong", mutate: func(r *DecisionRequest) { r.DecisionType = "" }, field: "decision_type"},
		{name: "jenis asing", mutate: func(r *DecisionRequest) { r.DecisionType = "DAMAI" }, field: "decision_type"},
		{
			name:   "sanksi tanpa rincian",
			mutate: func(r *DecisionRequest) { r.SanctionDetail = "  " },
			field:  "sanction_detail",
		},
		{
			name:   "tanggal masa depan",
			mutate: func(r *DecisionRequest) { r.DecidedAt = "2026-11-29" },
			field:  "decided_at",
		},
		{
			name:   "format tanggal salah",
			mutate: func(r *DecisionRequest) { r.DecidedAt = "28-11-2026" },
			field:  "decided_at",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := validDecision()
			tt.mutate(&req)
			_, appErr := req.Validate(now)
			if appErr == nil || appErr.Status != 422 {
				t.Fatalf("ingin 422, dapat %+v", appErr)
			}
			if appErr.Fields[tt.field] == "" {
				t.Errorf("tidak ada pesan untuk %q: %+v", tt.field, appErr.Fields)
			}
		})
	}
}

func validDelivery() DeliveryRequest {
	return DeliveryRequest{
		DeliveredTo: "Korban dan pendamping",
		DeliveredAt: "2026-11-28",
		Note:        "Disampaikan langsung",
	}
}

func TestDeliveryValidate(t *testing.T) {
	now := fixedNow()

	t.Run("valid", func(t *testing.T) {
		got, appErr := validDelivery().Validate(now)
		if appErr != nil {
			t.Fatalf("tidak ingin error: %+v", appErr)
		}
		if !got.DeliveredAt.Equal(startOfDay(now)) {
			t.Errorf("tanggal = %v", got.DeliveredAt)
		}
	})

	t.Run("penerima kosong", func(t *testing.T) {
		req := validDelivery()
		req.DeliveredTo = " "
		_, appErr := req.Validate(now)
		if appErr == nil || appErr.Fields["delivered_to"] == "" {
			t.Fatalf("ingin error delivered_to, dapat %+v", appErr)
		}
	})

	t.Run("tanggal masa depan", func(t *testing.T) {
		req := validDelivery()
		req.DeliveredAt = "2026-12-01"
		_, appErr := req.Validate(now)
		if appErr == nil || appErr.Fields["delivered_at"] == "" {
			t.Fatalf("ingin error delivered_at, dapat %+v", appErr)
		}
	})
}

func TestCheckClosePrerequisites(t *testing.T) {
	pemantauan := string(workflow.Pemantauan)
	keputusan := string(workflow.Keputusan)

	tests := []struct {
		name         string
		decisionType string
		status       string
		hasDelivery  bool
		hasRestored  bool
		wantErr      bool
	}{
		{
			name: "sanksi legasi pemantauan siap ditutup", decisionType: "SANKSI", status: pemantauan,
			hasDelivery: true, wantErr: false,
		},
		{
			name: "sanksi dari keputusan siap ditutup", decisionType: "SANKSI", status: keputusan,
			hasDelivery: true, wantErr: false,
		},
		{
			name: "sanksi tanpa penyampaian", decisionType: "SANKSI", status: pemantauan,
			hasDelivery: false, wantErr: true,
		},
		{
			name: "sanksi belum ada keputusan", decisionType: "SANKSI", status: "REKOMENDASI",
			hasDelivery: true, wantErr: true,
		},
		{
			name: "tidak terbukti dengan pemulihan", decisionType: "TIDAK_TERBUKTI", status: keputusan,
			hasDelivery: true, hasRestored: true, wantErr: false,
		},
		{
			name: "tidak terbukti tanpa pemulihan", decisionType: "TIDAK_TERBUKTI", status: keputusan,
			hasDelivery: true, hasRestored: false, wantErr: true,
		},
		{
			name: "belum ada keputusan", decisionType: "", status: keputusan,
			hasDelivery: true, wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := checkClosePrerequisites(tt.decisionType, tt.status, tt.hasDelivery, tt.hasRestored)
			if tt.wantErr {
				if err == nil || httpx.FromError(err).Status != 409 {
					t.Fatalf("ingin 409, dapat %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("tidak ingin error: %v", err)
			}
		})
	}
}
