package analysis

import "testing"

func validAnalysisRequest() AnalysisRequest {
	return AnalysisRequest{
		PartyID:          12,
		Outcome:          OutcomeTerbukti,
		Track:            TrackPPKPT,
		ViolationID:      "SEKSUAL",
		SanctionID:       "S006",
		DeliberationNote: "Musyawarah Satgas.",
		Factors:          []FactorRequest{{FactorID: "AGGRAVATING_03", EvidenceNote: "BAI hal. 3"}},
		FollowupIDs:      []string{"R04", "R05"},
	}
}

func TestAnalysisRequestValidate(t *testing.T) {
	t.Run("valid PPKPT", func(t *testing.T) {
		input, appErr := validAnalysisRequest().Validate()
		if appErr != nil {
			t.Fatalf("tidak ingin error: %+v", appErr)
		}
		if input.Track != TrackPPKPT || input.Outcome != OutcomeTerbukti || len(input.FollowupIDs) != 2 {
			t.Fatalf("hasil = %+v", input)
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
		req.ViolationID = ""
		req.EthicsViolationID = "E01"
		req.SanctionID = "S023"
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
		{"PPKPT tanpa unsur", func(r *AnalysisRequest) { r.ViolationID = "" }, "violation_id"},
		{"PPKPT memakai unsur etik", func(r *AnalysisRequest) { r.EthicsViolationID = "E01" }, "ethics_violation_id"},
		{"KODE_ETIK tanpa unsur", func(r *AnalysisRequest) {
			r.Track = TrackKodeEtik
			r.ViolationID = ""
		}, "ethics_violation_id"},
		{"KODE_ETIK memakai unsur PPKPT", func(r *AnalysisRequest) {
			r.Track = TrackKodeEtik
			r.EthicsViolationID = "E01"
		}, "violation_id"},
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
