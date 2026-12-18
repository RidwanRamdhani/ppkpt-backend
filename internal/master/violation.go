package master

import "strings"

// Daftar jenis dugaan kekerasan pada master (ppkpt_master.violations).
//
// Sumber kebenaran tetap database: foreign key report_violations.violation_id
// dan `INSERT ... SELECT ... FROM ppkpt_master.violations` di service. Daftar
// ini hanya validasi awal agar payload dengan kode tak dikenal ditolak 422
// sebelum menyentuh database. Menambah jenis ke-7 wajib lewat migrasi master
// baru (versi ber-ID baru, imutabel) sekaligus memperbarui daftar ini.
const (
	ViolationFisik        = "FISIK"
	ViolationPsikis       = "PSIKIS"
	ViolationPerundungan  = "PERUNDUNGAN"
	ViolationSeksual      = "SEKSUAL"
	ViolationDiskriminasi = "DISKRIMINASI"
	ViolationKebijakan    = "KEBIJAKAN"
)

// ViolationIDs adalah seluruh ID master yang valid, berurutan untuk tampilan.
var ViolationIDs = []string{
	ViolationFisik,
	ViolationPsikis,
	ViolationPerundungan,
	ViolationSeksual,
	ViolationDiskriminasi,
	ViolationKebijakan,
}

// legacyViolationAliases memetakan kode tabel lama violation_types (migrasi
// 0001) ke ID master. Dua kode berbeda; empat lainnya sudah identik. Dipakai
// selama transisi deploy frontend (R15) agar bundle lama yang ter-cache tidak
// menerima 422 massal.
var legacyViolationAliases = map[string]string{
	"DISKRIMINASI_INTOLERANSI": ViolationDiskriminasi,
	"KEBIJAKAN_KEKERASAN":      ViolationKebijakan,
}

var violationIDSet = func() map[string]struct{} {
	set := make(map[string]struct{}, len(ViolationIDs))
	for _, id := range ViolationIDs {
		set[id] = struct{}{}
	}
	return set
}()

// NormalizeViolationID merapikan input (trim, huruf besar) lalu menerjemahkan
// alias kode lama ke ID master. Nilai yang tidak dikenal dikembalikan apa
// adanya agar pemanggil dapat memvalidasi dan memberi pesan 422.
func NormalizeViolationID(raw string) string {
	code := strings.ToUpper(strings.TrimSpace(raw))
	if alias, ok := legacyViolationAliases[code]; ok {
		return alias
	}
	return code
}

// IsViolationID melaporkan apakah nilai (setelah normalisasi) adalah ID master
// yang dikenal.
func IsViolationID(raw string) bool {
	_, ok := violationIDSet[NormalizeViolationID(raw)]
	return ok
}
