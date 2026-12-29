package cases

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/RidwanRamdhani/ppkpt-backend/internal/referral"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/review"
)

func TestMaskReporter(t *testing.T) {
	age := 21
	view := &ReporterView{
		Name:        "Nama Asli",
		Age:         &age,
		Gender:      "PEREMPUAN",
		Category:    "MAHASISWA",
		Institution: "Telkom University",
		Faculty:     "Fakultas Rekayasa Industri",
		Program:     "Informatika",
		IDNumber:    "123456789",
		Phone:       "+628123456789",
		Email:       "asli@example.test",
	}

	maskReporter(view)

	if view.Name != maskedReporterName || !view.Masked {
		t.Fatalf("identitas tidak disamarkan: %+v", view)
	}
	for field, value := range map[string]string{
		"id_number": view.IDNumber,
		"phone":     view.Phone,
		"email":     view.Email,
		"faculty":   view.Faculty,
		"program":   view.Program,
	} {
		if value != "" {
			t.Errorf("%s masih terisi: %q", field, value)
		}
	}
	if view.Age == nil || *view.Age != age {
		t.Error("usia pelapor seharusnya tetap ada")
	}
	if view.Category != "MAHASISWA" {
		t.Error("kategori pelapor seharusnya tetap ada")
	}
	if view.Faculty != "" || view.Program != "" {
		t.Errorf("faculty/program masih terisi: %q / %q", view.Faculty, view.Program)
	}
	if view.Institution != "Telkom University" {
		t.Errorf("institusi seharusnya tetap ada: %q", view.Institution)
	}
}

func TestMaskReporterNilAman(t *testing.T) {
	maskReporter(nil)
}

func TestMaskReporterParty(t *testing.T) {
	view := &PartyView{
		ID:              7,
		PartyType:       "KORBAN",
		Name:            "Nama Asli",
		Gender:          "PEREMPUAN",
		Category:        "MAHASISWA",
		Institution:     "Telkom University",
		Faculty:         "FRI",
		Program:         "Informatika",
		IDNumber:        "123456789",
		Contact:         "+628123456789",
		RelationToOther: "Diri sendiri",
	}

	maskReporterParty(view)

	if view.Name != maskedReporterName {
		t.Errorf("nama pihak = %q, ingin %q", view.Name, maskedReporterName)
	}
	for field, value := range map[string]string{
		"id_number":         view.IDNumber,
		"contact":           view.Contact,
		"faculty":           view.Faculty,
		"program":           view.Program,
		"relation_to_other": view.RelationToOther,
	} {
		if value != "" {
			t.Errorf("%s masih terisi: %q", field, value)
		}
	}
	if view.ID != 7 || view.PartyType != "KORBAN" {
		t.Errorf("identitas teknis pihak berubah: %+v", view)
	}
	if view.Gender != "PEREMPUAN" || view.Category != "MAHASISWA" || view.Institution != "Telkom University" {
		t.Errorf("field aman pihak hilang: %+v", view)
	}
	maskReporterParty(nil)
}

func TestMaskReporterParties(t *testing.T) {
	targetID := int64(7)
	refName := "Nama Asli"
	detail := &SatgasDetail{
		Parties: []PartyView{
			{
				ID: 7, PartyType: "KORBAN", Name: "Nama Asli", Gender: "PEREMPUAN",
				Category: "MAHASISWA", Institution: "Telkom University", IDNumber: "123",
				Contact: "0812", Faculty: "FRI", Program: "Informatika", RelationToOther: "Diri sendiri",
			},
			{
				ID: 8, PartyType: "TERLAPOR", Name: "Nama Terlapor", Gender: "LAKI_LAKI",
				Category: "MAHASISWA", Institution: "Telkom University", IDNumber: "456",
			},
			{
				ID: 9, PartyType: "SAKSI", Name: "Nama Saksi", IDNumber: "789",
			},
		},
		Sessions: []review.SessionView{{
			ID: 1,
			Participants: []review.SessionParticipantView{
				{PartyID: 7, PartyType: "KORBAN", PartyName: "Nama Asli"},
				{PartyID: 8, PartyType: "TERLAPOR", PartyName: "Nama Terlapor"},
			},
		}},
		Referrals: []referral.ReferralView{
			{ID: 1, TargetPartyID: &targetID, TargetPartyName: &refName},
			{ID: 2, TargetPartyName: strPtrView("Tanpa Target")},
		},
	}

	maskReporterParties(detail)

	if detail.Parties[0].Name != maskedReporterName || detail.Parties[0].IDNumber != "" ||
		detail.Parties[0].Faculty != "" || detail.Parties[0].Program != "" || detail.Parties[0].Contact != "" {
		t.Errorf("partai KORBAN masih bocor: %+v", detail.Parties[0])
	}
	if detail.Parties[0].Gender != "PEREMPUAN" || detail.Parties[0].Category != "MAHASISWA" ||
		detail.Parties[0].Institution != "Telkom University" {
		t.Errorf("field aman partai KORBAN hilang: %+v", detail.Parties[0])
	}
	if detail.Parties[1].Name != "Nama Terlapor" || detail.Parties[1].IDNumber != "456" {
		t.Errorf("partai TERLAPOR ikut berubah: %+v", detail.Parties[1])
	}
	if detail.Parties[2].Name != "Nama Saksi" || detail.Parties[2].IDNumber != "789" {
		t.Errorf("partai SAKSI ikut berubah: %+v", detail.Parties[2])
	}
	if detail.Sessions[0].Participants[0].PartyName != maskedReporterName {
		t.Errorf("nama peserta KORBAN di sesi masih bocor: %+v", detail.Sessions[0].Participants[0])
	}
	if detail.Sessions[0].Participants[1].PartyName != "Nama Terlapor" {
		t.Errorf("nama peserta TERLAPOR di sesi ikut berubah: %+v", detail.Sessions[0].Participants[1])
	}
	if detail.Referrals[0].TargetPartyName == nil || *detail.Referrals[0].TargetPartyName != maskedReporterName {
		t.Errorf("nama target rujukan KORBAN masih bocor: %+v", detail.Referrals[0])
	}
	if detail.Referrals[1].TargetPartyName == nil || *detail.Referrals[1].TargetPartyName != "Tanpa Target" {
		t.Errorf("rujukan tanpa target ikut berubah: %+v", detail.Referrals[1])
	}
	maskReporterParties(nil)
}

func strPtrView(v string) *string { return &v }

func TestOfficialListTidakMemuatDataPihak(t *testing.T) {
	submitted := time.Now()
	page := ListPage{
		Items: []OfficialListItem{{
			ID:             1,
			CaseNumber:     "12345678",
			ViolationTypes: []string{"PERUNDUNGAN"},
			Channel:        "PORTAL",
			Status:         "REKOMENDASI",
			AssignedTo:     &Assignee{ID: 9, Name: "Satgas A"},
			Conclusion: &ConclusionSummary{
				Result:           "TERBUKTI",
				SubmissionStatus: "DIAJUKAN",
				SubmittedAt:      &submitted,
			},
			CanReview: true,
			CreatedAt: submitted,
		}},
		Page:     1,
		PageSize: 20,
		Total:    1,
	}

	raw, err := json.Marshal(page)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	body := string(raw)

	for _, forbidden := range []string{
		`"reporter"`, `"parties"`, `"victim"`, `"accused"`,
		`"chronology"`, `"incidents"`, `"evidences"`, `"relatives"`,
	} {
		if strings.Contains(body, forbidden) {
			t.Errorf("proyeksi Pejabat memuat %s: %s", forbidden, body)
		}
	}
	if !strings.Contains(body, `"can_review":true`) {
		t.Errorf("can_review tidak ada: %s", body)
	}
}

func TestReadyToReview(t *testing.T) {
	tests := []struct {
		name       string
		status     string
		conclusion *ConclusionSummary
		want       bool
	}{
		{"diajukan", "REKOMENDASI", &ConclusionSummary{SubmissionStatus: "DIAJUKAN"}, true},
		{"masih draf", "REKOMENDASI", &ConclusionSummary{SubmissionStatus: "DRAF"}, false},
		{"belum rekomendasi", "PEMERIKSAAN", &ConclusionSummary{SubmissionStatus: "DIAJUKAN"}, false},
		{"tanpa kesimpulan", "REKOMENDASI", nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := readyToReview(tt.status, tt.conclusion); got != tt.want {
				t.Fatalf("readyToReview() = %v, ingin %v", got, tt.want)
			}
		})
	}
}

func TestConclusionSummary(t *testing.T) {
	result := "TERBUKTI"
	status := "DIAJUKAN"
	at := time.Now()
	got := conclusionSummary(&result, &status, &at)
	if got == nil || got.Result != result || got.SubmissionStatus != status {
		t.Fatalf("conclusionSummary() = %+v", got)
	}
	if conclusionSummary(nil, nil, nil) != nil {
		t.Fatal("kesimpulan kosong seharusnya nil")
	}
}

func TestNonNilStrings(t *testing.T) {
	got := nonNilStrings(nil)
	if got == nil || len(got) != 0 {
		t.Fatalf("nonNilStrings(nil) = %#v", got)
	}
}
