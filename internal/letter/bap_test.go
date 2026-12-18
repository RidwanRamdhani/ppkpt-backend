package letter

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func sampleBAP(chronology int) BAPData {
	d := BAPData{
		CaseNumber: "20481735",
		Number:     "007/BAP/PPKPT/XII/2026",
		Subject:    "Pengaduan dugaan kekerasan seksual",
		Reporter: BAPPerson{Name: "Rina Pelapor", Gender: "Perempuan", IDNumber: "1301200001",
			Unit: "S1 Informatika / Fakultas Informatika", Relation: "Teman korban", Campus: "Telkom University Bandung",
			Phone: "081234567890", Birth: "Bandung, 1 Januari 2004"},
		Accused: []BAPPerson{
			{Name: "Terlapor Satu", Gender: "Laki-laki", IDNumber: "1301200002", Unit: "S1 Sistem Informasi", Campus: "Telkom University Bandung"},
			{Name: "Terlapor Dua", Gender: "Laki-laki"},
		},
		Victims:           []BAPPerson{{Name: "Sari Korban", Gender: "Perempuan", Relation: "Teman sekelas"}},
		IncidentDate:      "1. 2 Desember 2026\n2. 5 Desember 2026 – 6 Desember 2026",
		IncidentLocation:  "1. Gedung Kuliah Umum, lantai 3\n2. Sekretariat UKM",
		IncidentTime:      "Sekitar pukul 19.00 WIB",
		ViolenceTypes:     "Seksual, Psikis",
		EvidenceTypes:     "Foto (2 berkas), Tautan (1)",
		EvidenceNote:      "Tangkapan layar percakapan WhatsApp yang berisi ancaman.",
		ReportedElsewhere: true,
		ReportedTo:        "Dosen wali",
		Efforts:           "Pelapor telah menyimpan bukti percakapan dan menemani korban.",
		Expectation:       "Terlapor mendapat sanksi dan korban mendapat pendampingan psikologis.",
		ReporterName:      "Rina Pelapor",
		Author:            "Satgas B",
		Attachments:       "1. Tangkapan layar percakapan",
		AcknowledgedBy:    "Dr. Siti Rahmawati",
	}
	for i := 0; i < chronology; i++ {
		d.Chronology = append(d.Chronology, BAPChronology{Time: "2 Desember 2026", Description: strings.Repeat("Uraian kejadian yang cukup panjang untuk diuji. ", 3)})
	}
	return d
}

func TestRenderBAP(t *testing.T) {
	pdf, err := RenderBAP(sampleBAP(4))
	if err != nil {
		t.Fatalf("RenderBAP: %v", err)
	}
	if !bytes.HasPrefix(pdf, []byte("%PDF-1.4")) || !bytes.Contains(pdf, []byte("/DCTDecode")) {
		t.Fatalf("PDF tidak memuat latar JPEG")
	}
	if !bytes.Contains(pdf, []byte("/Count 3")) && !bytes.Contains(pdf, []byte("/Count 2")) && !bytes.Contains(pdf, []byte("/Count 4")) {
		t.Fatalf("jumlah halaman tidak wajar")
	}
}

func TestRenderBAPKosongTetapValid(t *testing.T) {
	pdf, err := RenderBAP(BAPData{})
	if err != nil || !bytes.HasPrefix(pdf, []byte("%PDF")) {
		t.Fatalf("RenderBAP kosong: %v", err)
	}
}

func TestBAPFileName(t *testing.T) {
	if got := BAPFileName("20481735"); got != "Berita-Acara-Pengaduan-20481735.pdf" {
		t.Fatalf("BAPFileName = %q", got)
	}
}

func TestWriteBAPSample(t *testing.T) {
	out := os.Getenv("LETTER_SAMPLE_OUT")
	if out == "" {
		t.Skip("set LETTER_SAMPLE_OUT untuk menulis contoh PDF")
	}
	pdf, err := RenderBAP(sampleBAP(4))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(out, "sample-bap.pdf"), pdf, 0o644); err != nil {
		t.Fatal(err)
	}
}
