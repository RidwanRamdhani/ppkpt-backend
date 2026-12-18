// Package letter menyusun dokumen PDF Surat Tugas Satgas PPKPT mengikuti
// template "template surat tugss ppkpt.docx": kop Telkom University, identitas
// Ketua Satgas, tabel anggota yang ditugaskan, nomor laporan kasus, dan blok
// tanda tangan.
package letter

import (
	_ "embed"
	"fmt"
	"strings"
	"sync"
	"time"
)

// Member adalah satu baris tabel petugas pada surat tugas.
type Member struct {
	Name        string
	NIP         string
	Description string
}

// Data adalah isi dinamis surat tugas.
type Data struct {
	LetterNumber string
	LetterDate   time.Time
	City         string
	ChairName    string
	ChairNIP     string
	CaseNumber   string
	Members      []Member
}

const (
	// DefaultCity mengikuti template ("Bandung, ...").
	DefaultCity = "Bandung"
	// MemberDescription adalah keterangan baku pada tabel template.
	MemberDescription = "Anggota Satgas"
	// LeadDescription menandai penanggung jawab kasus pada tabel.
	LeadDescription = "Anggota Satgas (Penanggung Jawab)"

	// Margin template surat tugas: kiri 1446 twip, kanan 1049 twip, atas
	// 2041 twip; tab label pada 2154 twip dari margin kiri.
	letterLeft  = 72.3
	letterRight = pageWidth - 52.45
	tabStop     = letterLeft + 107.7

	bodySize    = 11.0
	bodyLeading = 15.5
	paraGap     = 9.0
	tableSize   = 10.0
)

var (
	//go:embed assets/kop-logo.png
	kopLogoPNG []byte
	//go:embed assets/footer-alamat.png
	footerAddressPNG []byte
	//go:embed assets/footer-garis.png
	footerLinePNG []byte

	assetsOnce sync.Once
	assetsErr  error
	kopLogo    *pdfImage
	footerAddr *pdfImage
	footerLine *pdfImage
)

func loadAssets() error {
	assetsOnce.Do(func() {
		if kopLogo, assetsErr = loadPNG("ImKop", kopLogoPNG); assetsErr != nil {
			return
		}
		if footerAddr, assetsErr = loadPNG("ImAlamat", footerAddressPNG); assetsErr != nil {
			return
		}
		footerLine, assetsErr = loadPNG("ImGaris", footerLinePNG)
	})
	return assetsErr
}

var monthNames = [...]string{
	"Januari", "Februari", "Maret", "April", "Mei", "Juni",
	"Juli", "Agustus", "September", "Oktober", "November", "Desember",
}

// FormatDate memformat tanggal dalam bahasa Indonesia, mis. "17 Desember 2026".
func FormatDate(t time.Time) string {
	return fmt.Sprintf("%d %s %d", t.Day(), monthNames[t.Month()-1], t.Year())
}

// FileName adalah nama berkas unduhan yang aman untuk header
// Content-Disposition.
func FileName(caseNumber string) string {
	var b strings.Builder
	for _, r := range caseNumber {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "Surat-Tugas.pdf"
	}
	return "Surat-Tugas-" + b.String() + ".pdf"
}

// Render menghasilkan PDF surat tugas.
func Render(data Data) ([]byte, error) {
	if err := loadAssets(); err != nil {
		return nil, err
	}
	city := strings.TrimSpace(data.City)
	if city == "" {
		city = DefaultCity
	}

	r := newRenderer("Surat Tugas "+data.CaseNumber, letterLayout)

	// Judul dan nomor surat.
	r.y += 12
	r.centered("SURAT TUGAS", fontBold, 12, true)
	r.y += 4
	r.centered("Nomor: "+data.LetterNumber, fontBold, bodySize, false)
	r.y += paraGap + 6

	r.paragraph("Yang bertanda tangan di bawah ini:", fontRegular, false)
	r.field("Nama", data.ChairName)
	r.field("NIP", data.ChairNIP)
	r.field("Jabatan", "Ketua Satuan Tugas PPKPT")
	r.y += paraGap - 4

	r.paragraph("Dengan ini menugaskan kepada nama-nama di bawah ini:", fontRegular, false)
	r.y += 7
	r.table(letterTableColumns[:], letterTableHeader[:], memberRows(data.Members), tableSize)
	r.y += paraGap + 4

	r.paragraph("Untuk melaksanakan tugas sebagai Tim Satuan Tugas Pencegahan dan Penanganan Kekerasan "+
		"(Satgas PPKPT) dalam rangka menjalankan salah satu tugas Satgas, yaitu penanganan kasus dengan "+
		"nomor laporan "+data.CaseNumber+".", fontRegular, true)
	r.y += paraGap
	r.paragraph("Dalam pelaksanaan tugas tersebut, tim bertanggung jawab untuk menindaklanjuti laporan yang "+
		"diterima, melakukan proses penanganan sesuai dengan ketentuan dan prosedur yang berlaku, memberikan "+
		"pendampingan kepada korban sesuai kebutuhan, menjaga kerahasiaan seluruh pihak yang terlibat, serta "+
		"menyusun laporan hasil pelaksanaan tugas kepada pimpinan.", fontRegular, true)
	r.y += paraGap
	r.paragraph("Demikian surat tugas ini dibuat dengan sebenar-benarnya untuk dilaksanakan dengan "+
		"sebaik-baiknya, atas perhatiannya diucapkan terima kasih.", fontRegular, true)
	r.y += paraGap

	// Blok tanda tangan tidak boleh terpotong antarhalaman.
	const signatureBlock = bodyLeading*4 + 62
	r.ensureSpace(signatureBlock)
	r.paragraph(city+", "+FormatDate(data.LetterDate), fontBold, false)
	r.y += 2
	r.paragraph("Ketua Satuan Tugas PPKPT", fontBold, false)
	r.y += 62
	r.lineText(r.lay.left, data.ChairName, fontBold, bodySize, true)
	r.y += 4
	r.paragraph("NIP. "+data.ChairNIP, fontBold, false)

	return r.doc.bytes()
}

// letterLayout adalah tata letak surat tugas: kop Telkom University di kanan
// atas dan alamat kampus di footer setiap halaman.
var letterLayout = layout{
	left:  letterLeft,
	right: letterRight,
	top:   102.05,
	limit: 728.0, // di atas gambar footer
	decorate: func(r *renderer, _ int) {
		r.doc.drawImage(kopLogo, pageWidth-24-164.41, 24.1, 164.41, 54.8)
		r.doc.drawImage(footerAddr, (pageWidth-467.72)/2, 740, 467.72, 62.72)
		r.doc.drawImage(footerLine, 0, 806, pageWidth, 7.17)
	},
}

// Lebar kolom tabel petugas mengikuti proporsi template (No, Nama, NIP,
// Keterangan).
var (
	letterTableColumns = [4]float64{34, 176, 118, (letterRight - letterLeft) - 34 - 176 - 118}
	letterTableHeader  = [4]string{"No", "Nama", "NIP", "Keterangan"}
)

func memberRows(members []Member) [][]string {
	rows := make([][]string, len(members))
	for i, m := range members {
		nip := strings.TrimSpace(m.NIP)
		if nip == "" {
			nip = "-"
		}
		desc := strings.TrimSpace(m.Description)
		if desc == "" {
			desc = MemberDescription
		}
		rows[i] = []string{fmt.Sprintf("%d", i+1), m.Name, nip, desc}
	}
	return rows
}

// field menulis baris "Label<tab>: nilai" seperti identitas Ketua Satgas.
func (r *renderer) field(label, value string) {
	r.labelValue(r.lay.left, tabStop, label, value, fontBold, fontBold, bodySize, bodyLeading+2)
}
