package master

// Revisi R24: followup master dipisah menurut level pencatatan.
//
//   - Per terlapor (case_analysis_followups): R01–R03 untuk terlapor
//     TIDAK_TERBUKTI; R04 (sanksi administratif) untuk terlapor TERBUKTI.
//   - Tingkat kasus (recommendations.followup_id): R05–R08 untuk korban,
//     saksi, dan kebijakan (outcome TERBUKTI).
//
// Sumber kebenaran tetap database (FK ke ppkpt_master.followups); daftar ini
// menjaga penempatan level saat validasi payload. Perubahan master followups
// wajib lewat migrasi baru sekaligus memperbarui daftar ini.
const (
	FollowupPemulihanNamaBaik       = "R01"
	FollowupKeberlanjutanTerlapor   = "R02"
	FollowupPemulihanPsikisTerlapor = "R03"
	FollowupSanksiAdministratif     = "R04"
	FollowupPendampinganKorbanSaksi = "R05"
	FollowupKeberlanjutanKorban     = "R06"
	FollowupKonselingPencegahan     = "R07"
	FollowupPembatalanKebijakan     = "R08"
)

var caseLevelFollowupSet = map[string]struct{}{
	FollowupPendampinganKorbanSaksi: {},
	FollowupKeberlanjutanKorban:     {},
	FollowupKonselingPencegahan:     {},
	FollowupPembatalanKebijakan:     {},
}

// IsTerlaporFollowup melaporkan apakah followup boleh dicatat pada analisis
// per terlapor untuk outcome tertentu.
func IsTerlaporFollowup(outcome, followupID string) bool {
	switch outcome {
	case "TERBUKTI":
		return followupID == FollowupSanksiAdministratif
	case "TIDAK_TERBUKTI":
		return followupID == FollowupPemulihanNamaBaik ||
			followupID == FollowupKeberlanjutanTerlapor ||
			followupID == FollowupPemulihanPsikisTerlapor
	default:
		return false
	}
}

// IsCaseFollowup melaporkan apakah followup boleh dicatat pada rekomendasi
// kesimpulan tingkat kasus (R05–R08).
func IsCaseFollowup(followupID string) bool {
	_, ok := caseLevelFollowupSet[followupID]
	return ok
}
