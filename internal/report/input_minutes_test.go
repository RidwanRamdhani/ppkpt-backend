package report_test

import (
	"strings"
	"testing"
)

// Isian opsional untuk Berita Acara: boleh kosong, di-trim, dan dibatasi
// panjangnya.
func TestValidateIsianBeritaAcaraOpsional(t *testing.T) {
	req := validRequest()
	if _, appErr := req.Validate(fixedNow()); appErr != nil {
		t.Fatalf("tanpa isian opsional harus valid: %v", appErr.Fields)
	}

	req.Reporter.BirthInfo = "  Bandung, 1 Januari 2004 "
	req.Reporter.RelationToVictim = " Teman sekelas "
	req.Victim.BirthInfo = "Garut, 2 Februari 2005"
	req.Accused[0].BirthInfo = " Jakarta, 3 Maret 2000"
	req.Accused[0].Contact = "08123"
	req.Incidents[0].TimeInfo = " sekitar pukul 19.00 "
	sub, appErr := req.Validate(fixedNow())
	if appErr != nil {
		t.Fatalf("Validate = %v", appErr.Fields)
	}
	if sub.Reporter.BirthInfo != "Bandung, 1 Januari 2004" || sub.Reporter.RelationToVictim != "Teman sekelas" ||
		sub.Victim.BirthInfo != "Garut, 2 Februari 2005" || sub.Accused[0].BirthInfo != "Jakarta, 3 Maret 2000" ||
		sub.Incidents[0].TimeInfo != "sekitar pukul 19.00" {
		t.Errorf("normalisasi = %+v %+v %+v %+v", sub.Reporter, sub.Victim, sub.Accused[0], sub.Incidents[0])
	}

	long := strings.Repeat("x", 101)
	req.Reporter.BirthInfo = long
	req.Reporter.RelationToVictim = long
	req.Victim.BirthInfo = long
	req.Accused[0].BirthInfo = long
	req.Incidents[0].TimeInfo = strings.Repeat("x", 51)
	_, appErr = req.Validate(fixedNow())
	if appErr == nil {
		t.Fatal("isian terlalu panjang harus ditolak")
	}
	requireFields(t, appErr, "reporter.birth_info", "reporter.relation_to_victim",
		"victim.birth_info", "accused[0].birth_info", "incidents[0].time_info")
}
