package report_test

import (
	"testing"

	"github.com/RidwanRamdhani/ppkpt-backend/internal/report"
)

func fingerprintOf(t *testing.T, req report.SubmitRequest) string {
	t.Helper()
	sub, appErr := req.Validate(fixedNow())
	if appErr != nil {
		t.Fatalf("Validate = %v (fields: %v), ingin valid", appErr, appErr.Fields)
	}
	return report.Fingerprint(sub)
}

func TestFingerprintStabil(t *testing.T) {
	base := validRequest()
	baseFP := fingerprintOf(t, base)
	if len(baseFP) != 64 {
		t.Fatalf("panjang fingerprint = %d, ingin 64 hex", len(baseFP))
	}

	// Payload identik menghasilkan fingerprint sama.
	if got := fingerprintOf(t, validRequest()); got != baseFP {
		t.Errorf("payload identik menghasilkan fingerprint berbeda: %s vs %s", got, baseFP)
	}

	// Perbedaan kapitalisasi dan spasi tidak mengubah fingerprint.
	variant := validRequest()
	variant.Reporter.Name = "  PELAPOR   uji "
	variant.Incidents[0].Location = " gedung  a "
	variant.Incidents[0].Description = "KEJADIAN   uji "
	if got := fingerprintOf(t, variant); got != baseFP {
		t.Errorf("variasi kapitalisasi/spasi mengubah fingerprint: %s vs %s", got, baseFP)
	}

	// Urutan jenis dugaan dan tautan bukti tidak mengubah fingerprint.
	a := validRequest()
	a.ViolationTypes = []string{"PERUNDUNGAN", "FISIK"}
	a.EvidenceLinks = []report.EvidenceLinkRequest{
		{URL: "https://youtu.be/satu"},
		{URL: "https://youtu.be/dua"},
	}
	b := validRequest()
	b.ViolationTypes = []string{"FISIK", "PERUNDUNGAN"}
	b.EvidenceLinks = []report.EvidenceLinkRequest{
		{URL: "https://youtu.be/dua"},
		{URL: "https://youtu.be/satu"},
	}
	if fa, fb := fingerprintOf(t, a), fingerprintOf(t, b); fa != fb {
		t.Errorf("urutan jenis dugaan/tautan mengubah fingerprint: %s vs %s", fa, fb)
	}

	// Perubahan kecil pada isi laporan menghasilkan fingerprint berbeda.
	different := validRequest()
	different.Incidents[0].Description = "Kejadian uji!"
	if got := fingerprintOf(t, different); got == baseFP {
		t.Error("deskripsi berbeda seharusnya menghasilkan fingerprint berbeda")
	}
}
