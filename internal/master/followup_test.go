package master

import "testing"

func TestIsTerlaporFollowup(t *testing.T) {
	tests := []struct {
		outcome    string
		followupID string
		want       bool
	}{
		{"TERBUKTI", FollowupSanksiAdministratif, true},
		{"TERBUKTI", FollowupPendampinganKorbanSaksi, false},
		{"TERBUKTI", FollowupPemulihanNamaBaik, false},
		{"TIDAK_TERBUKTI", FollowupPemulihanNamaBaik, true},
		{"TIDAK_TERBUKTI", FollowupKeberlanjutanTerlapor, true},
		{"TIDAK_TERBUKTI", FollowupPemulihanPsikisTerlapor, true},
		{"TIDAK_TERBUKTI", FollowupSanksiAdministratif, false},
		{"TIDAK_TERBUKTI", FollowupPembatalanKebijakan, false},
		{"LAIN", FollowupSanksiAdministratif, false},
	}
	for _, tt := range tests {
		if got := IsTerlaporFollowup(tt.outcome, tt.followupID); got != tt.want {
			t.Errorf("IsTerlaporFollowup(%q, %q) = %v, ingin %v", tt.outcome, tt.followupID, got, tt.want)
		}
	}
}

func TestIsCaseFollowup(t *testing.T) {
	for _, id := range []string{FollowupPendampinganKorbanSaksi, FollowupKeberlanjutanKorban, FollowupKonselingPencegahan, FollowupPembatalanKebijakan} {
		if !IsCaseFollowup(id) {
			t.Errorf("IsCaseFollowup(%q) = false, ingin true", id)
		}
	}
	for _, id := range []string{FollowupPemulihanNamaBaik, FollowupKeberlanjutanTerlapor, FollowupPemulihanPsikisTerlapor, FollowupSanksiAdministratif, "R99", ""} {
		if IsCaseFollowup(id) {
			t.Errorf("IsCaseFollowup(%q) = true, ingin false", id)
		}
	}
}
