package analysis

import (
	"strings"
	"testing"
)

func validAnalysisRequest() AnalysisRequest {
	return AnalysisRequest{
		PartyID:          12,
		Outcome:          OutcomeTerbukti,
		Track:            TrackPPKPT,
		ViolationIDs:     []string{"SEKSUAL"},
		SanctionID:       "S006",
		DeliberationNote: "Musyawarah Satgas.",
		Factors:          []FactorRequest{{FactorID: "AGGRAVATING_03", EvidenceNote: "BAI hal. 3"}},
		FollowupIDs:      []string{"R04"},
	}
}

func TestAnalysisRequestValidate(t *testing.T) {
	t.Run("valid PPKPT", func(t *testing.T) {
		input, appErr := validAnalysisRequest().Validate()
		if appErr != nil {
			t.Fatalf("tidak ingin error: %+v", appErr)
		}
		if input.Track != TrackPPKPT || input.Outcome != OutcomeTerbukti || len(input.FollowupIDs) != 1 {
			t.Fatalf("hasil = %+v", input)
		}
		if len(input.ViolationIDs) != 1 || input.ViolationIDs[0] != "SEKSUAL" {
			t.Fatalf("unsur = %+v", input.ViolationIDs)
		}
	})

	t.Run("valid multi unsur PPKPT", func(t *testing.T) {
		req := validAnalysisRequest()
		req.ViolationIDs = []string{"SEKSUAL", "PSIKIS"}
		input, appErr := req.Validate()
		if appErr != nil {
			t.Fatalf("tidak ingin error: %+v", appErr)
		}
		if len(input.ViolationIDs) != 2 || input.ViolationIDs[0] != "SEKSUAL" || input.ViolationIDs[1] != "PSIKIS" {
			t.Fatalf("unsur = %+v", input.ViolationIDs)
		}
	})

	t.Run("valid multi unsur KODE_ETIK", func(t *testing.T) {
		req := validAnalysisRequest()
		req.Track = TrackKodeEtik
		req.ViolationIDs = nil
		req.EthicsViolationIDs = []string{"E01", "E03"}
		input, appErr := req.Validate()
		if appErr != nil {
			t.Fatalf("tidak ingin error: %+v", appErr)
		}
		if len(input.EthicsViolationIDs) != 2 || input.EthicsViolationIDs[1] != "E03" {
			t.Fatalf("unsur etik = %+v", input.EthicsViolationIDs)
		}
	})

	t.Run("valid field tunggal lama", func(t *testing.T) {
		req := validAnalysisRequest()
		req.ViolationIDs = nil
		req.ViolationID = "FISIK"
		input, appErr := req.Validate()
		if appErr != nil {
			t.Fatalf("tidak ingin error: %+v", appErr)
		}
		if len(input.ViolationIDs) != 1 || input.ViolationIDs[0] != "FISIK" {
			t.Fatalf("unsur = %+v", input.ViolationIDs)
		}
	})

	t.Run("valid multi sanksi", func(t *testing.T) {
		req := validAnalysisRequest()
		req.SanctionID = ""
		req.SanctionIDs = []string{"S006", "S001"}
		input, appErr := req.Validate()
		if appErr != nil {
			t.Fatalf("tidak ingin error: %+v", appErr)
		}
		if len(input.SanctionIDs) != 2 || input.SanctionIDs[0] != "S006" || input.SanctionIDs[1] != "S001" {
			t.Fatalf("sanksi = %+v", input.SanctionIDs)
		}
	})

	t.Run("valid KODE_ETIK", func(t *testing.T) {
		req := validAnalysisRequest()
		req.Track = TrackKodeEtik
		req.ViolationIDs = nil
		req.EthicsViolationIDs = []string{"E01"}
		req.Outcome = OutcomeTidakTerbukti
		req.SanctionID = ""
		req.FollowupIDs = []string{"R01"}
		if _, appErr := req.Validate(); appErr != nil {
			t.Fatalf("tidak ingin error: %+v", appErr)
		}
	})

	tests := []struct {
		name   string
		mutate func(*AnalysisRequest)
		field  string
	}{
		{"pihak kosong", func(r *AnalysisRequest) { r.PartyID = 0 }, "party_id"},
		{"outcome asing", func(r *AnalysisRequest) { r.Outcome = "MUNGKIN" }, "outcome"},
		{"track asing", func(r *AnalysisRequest) { r.Track = "PIDANA" }, "track"},
		{"PPKPT tanpa unsur", func(r *AnalysisRequest) { r.ViolationIDs = nil }, "violation_ids"},
		{"PPKPT memakai unsur etik", func(r *AnalysisRequest) { r.EthicsViolationIDs = []string{"E01"} }, "ethics_violation_ids"},
		{"KODE_ETIK tanpa unsur", func(r *AnalysisRequest) {
			r.Track = TrackKodeEtik
			r.ViolationIDs = nil
		}, "ethics_violation_ids"},
		{"KODE_ETIK memakai unsur PPKPT", func(r *AnalysisRequest) {
			r.Track = TrackKodeEtik
			r.EthicsViolationIDs = []string{"E01"}
		}, "violation_ids"},
		{"unsur PPKPT duplikat", func(r *AnalysisRequest) { r.ViolationIDs = []string{"SEKSUAL", "SEKSUAL"} }, "violation_ids"},
		{"unsur PPKPT kosong", func(r *AnalysisRequest) { r.ViolationIDs = []string{""} }, "violation_ids[0]"},
		{"unsur etik duplikat", func(r *AnalysisRequest) {
			r.Track = TrackKodeEtik
			r.ViolationIDs = nil
			r.EthicsViolationIDs = []string{"E01", "E01"}
		}, "ethics_violation_ids"},
		{"tanpa followup", func(r *AnalysisRequest) { r.FollowupIDs = nil }, "followup_ids"},
		{"followup duplikat", func(r *AnalysisRequest) { r.FollowupIDs = []string{"R04", "R04"} }, "followup_ids"},
		{"sanksi duplikat", func(r *AnalysisRequest) {
			r.SanctionID = ""
			r.SanctionIDs = []string{"S006", "S006"}
		}, "sanction_ids"},
		{"faktor duplikat", func(r *AnalysisRequest) {
			r.Factors = append(r.Factors, r.Factors[0])
		}, "factors[1].factor_id"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := validAnalysisRequest()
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
}

func TestAnalysisRequestValidateCustomEntries(t *testing.T) {
	t.Run("valid multiple custom dengan trimming", func(t *testing.T) {
		req := validAnalysisRequest()
		req.CustomFactors = []CustomFactorRequest{
			{Kind: FactorMitigating, Label: "  Korban dan pelaku telah berdamai  ", EvidenceNote: "  Berita acara  "},
			{Kind: FactorMitigating, Label: "Pelaku aktif kegiatan sosial"},
			{Kind: FactorAggravating, Label: "Pelaku mengulang perbuatan di unit lain"},
		}
		req.CustomSanctions = []CustomSanctionRequest{
			{Label: "  Pencatatan etik di RISET  ", Severity: SeverityRingan},
			{Label: "Wajib pelatihan integritas 3 bulan"},
		}
		input, appErr := req.Validate()
		if appErr != nil {
			t.Fatalf("tidak ingin error: %+v", appErr)
		}
		if len(input.CustomFactors) != 3 || input.CustomFactors[0].Label != "Korban dan pelaku telah berdamai" || input.CustomFactors[0].EvidenceNote != "Berita acara" {
			t.Fatalf("faktor custom = %+v", input.CustomFactors)
		}
		if len(input.CustomSanctions) != 2 || input.CustomSanctions[0].Label != "Pencatatan etik di RISET" || input.CustomSanctions[0].Severity != SeverityRingan {
			t.Fatalf("sanksi custom = %+v", input.CustomSanctions)
		}
		if input.CustomSanctions[1].Severity != "" {
			t.Errorf("severity kosong berubah = %q", input.CustomSanctions[1].Severity)
		}
	})

	t.Run("label sama beda jenis faktor diperbolehkan", func(t *testing.T) {
		req := validAnalysisRequest()
		req.CustomFactors = []CustomFactorRequest{
			{Kind: FactorMitigating, Label: "Catatan khusus"},
			{Kind: FactorAggravating, Label: "Catatan khusus"},
		}
		if _, appErr := req.Validate(); appErr != nil {
			t.Fatalf("tidak ingin error: %+v", appErr)
		}
	})

	t.Run("lima faktor per jenis diperbolehkan", func(t *testing.T) {
		req := validAnalysisRequest()
		for i := 0; i < maxCustomFactorsPerGroup; i++ {
			req.CustomFactors = append(req.CustomFactors,
				CustomFactorRequest{Kind: FactorMitigating, Label: "Meringankan " + string(rune('A'+i))},
				CustomFactorRequest{Kind: FactorAggravating, Label: "Memberatkan " + string(rune('A'+i))},
			)
		}
		input, appErr := req.Validate()
		if appErr != nil {
			t.Fatalf("tidak ingin error: %+v", appErr)
		}
		if len(input.CustomFactors) != 10 {
			t.Fatalf("faktor custom = %d, ingin 10", len(input.CustomFactors))
		}
	})

	tooManyFactors := func(kind string, count int) []CustomFactorRequest {
		items := make([]CustomFactorRequest, 0, count)
		for i := 0; i < count; i++ {
			items = append(items, CustomFactorRequest{Kind: kind, Label: "Faktor " + string(rune('A'+i))})
		}
		return items
	}
	tooManySanctions := func(count int) []CustomSanctionRequest {
		items := make([]CustomSanctionRequest, 0, count)
		for i := 0; i < count; i++ {
			items = append(items, CustomSanctionRequest{Label: "Sanksi " + string(rune('A'+i))})
		}
		return items
	}

	tests := []struct {
		name   string
		mutate func(*AnalysisRequest)
		field  string
	}{
		{"faktor custom kind asing", func(r *AnalysisRequest) {
			r.CustomFactors = []CustomFactorRequest{{Kind: "LAINNYA", Label: "X"}}
		}, "custom_factors[0].kind"},
		{"faktor custom label kosong", func(r *AnalysisRequest) {
			r.CustomFactors = []CustomFactorRequest{{Kind: FactorMitigating, Label: "   "}}
		}, "custom_factors[0].label"},
		{"faktor custom label terlalu panjang", func(r *AnalysisRequest) {
			r.CustomFactors = []CustomFactorRequest{{Kind: FactorMitigating, Label: strings.Repeat("a", maxCustomLabelRunes+1)}}
		}, "custom_factors[0].label"},
		{"faktor custom duplikat", func(r *AnalysisRequest) {
			r.CustomFactors = []CustomFactorRequest{
				{Kind: FactorMitigating, Label: "Sama"},
				{Kind: FactorMitigating, Label: "Sama"},
			}
		}, "custom_factors[1].label"},
		{"faktor custom lebih dari 5 per jenis", func(r *AnalysisRequest) {
			r.CustomFactors = tooManyFactors(FactorMitigating, maxCustomFactorsPerGroup+1)
		}, "custom_factors[5].kind"},
		{"sanksi custom label kosong", func(r *AnalysisRequest) {
			r.CustomSanctions = []CustomSanctionRequest{{Label: ""}}
		}, "custom_sanctions[0].label"},
		{"sanksi custom duplikat", func(r *AnalysisRequest) {
			r.CustomSanctions = []CustomSanctionRequest{{Label: "Sama"}, {Label: "Sama"}}
		}, "custom_sanctions[1].label"},
		{"sanksi custom severity asing", func(r *AnalysisRequest) {
			r.CustomSanctions = []CustomSanctionRequest{{Label: "Sanksi", Severity: "SANGAT_BERAT"}}
		}, "custom_sanctions[0].severity"},
		{"sanksi custom lebih dari 5", func(r *AnalysisRequest) {
			r.CustomSanctions = tooManySanctions(maxCustomSanctions + 1)
		}, "custom_sanctions[5].label"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := validAnalysisRequest()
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
}
