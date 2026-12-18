package letter

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func sampleData(members int) Data {
	d := Data{
		LetterNumber: "015/ST/PPKPT/XII/2026",
		LetterDate:   time.Date(2026, time.December, 17, 0, 0, 0, 0, time.UTC),
		ChairName:    "Dr. Siti Rahmawati, S.T., M.T.",
		ChairNIP:     "14780012",
		CaseNumber:   "PPKPT-2026-000123",
	}
	for i := 0; i < members; i++ {
		desc := MemberDescription
		if i == 0 {
			desc = LeadDescription
		}
		d.Members = append(d.Members, Member{Name: "Anggota Satgas Nomor " + string(rune('A'+i)), NIP: "1990010120", Description: desc})
	}
	return d
}

func TestRenderProducesPDF(t *testing.T) {
	pdf, err := Render(sampleData(3))
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if !bytes.HasPrefix(pdf, []byte("%PDF-1.4")) || !bytes.HasSuffix(pdf, []byte("%%EOF\n")) {
		t.Fatalf("bukan PDF yang valid")
	}
	if !bytes.Contains(pdf, []byte("/Count 1")) {
		t.Fatalf("surat dengan 3 anggota seharusnya satu halaman")
	}
}

func TestRenderManyMembersAddsPage(t *testing.T) {
	pdf, err := Render(sampleData(14))
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if !bytes.Contains(pdf, []byte("/Count 2")) {
		t.Fatalf("surat dengan banyak anggota seharusnya dua halaman")
	}
}

func TestFormatDate(t *testing.T) {
	got := FormatDate(time.Date(2026, time.August, 5, 0, 0, 0, 0, time.UTC))
	if got != "5 Agustus 2026" {
		t.Fatalf("FormatDate = %q", got)
	}
}

func TestWrapRespectsWidth(t *testing.T) {
	lines := wrap(strings.Repeat("kata ", 60), fontRegular, 11, 200)
	for _, line := range lines {
		if textWidth(line, fontRegular, 11) > 200 {
			t.Fatalf("baris terlalu lebar: %q", line)
		}
	}
	long := wrap(strings.Repeat("x", 300), fontRegular, 11, 100)
	if len(long) < 2 {
		t.Fatalf("kata panjang harus dipotong")
	}
}

func TestEncodeWinAnsi(t *testing.T) {
	got := encodeWinAnsi("é–(x)\n漢")
	want := []byte{0xE9, 0x96, '(', 'x', ')', ' ', '?'}
	if !bytes.Equal(got, want) {
		t.Fatalf("encodeWinAnsi = %v, want %v", got, want)
	}
}

func TestFileName(t *testing.T) {
	if got := FileName("PPKPT-2026/../01"); got != "Surat-Tugas-PPKPT-202601.pdf" {
		t.Fatalf("FileName = %q", got)
	}
}

func TestWriteSample(t *testing.T) {
	out := os.Getenv("LETTER_SAMPLE_OUT")
	if out == "" {
		t.Skip("set LETTER_SAMPLE_OUT untuk menulis contoh PDF")
	}
	for name, n := range map[string]int{"sample-3.pdf": 3, "sample-14.pdf": 14} {
		pdf, err := Render(sampleData(n))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(out, name), pdf, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
