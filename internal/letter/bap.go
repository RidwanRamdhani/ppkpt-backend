package letter

import (
	_ "embed"
	"fmt"
	"strings"
	"sync"
)

// Berita Acara Pengaduan (BAP) mengikuti template "[Draft] BAP Kasus.docx":
// latar kop/footer Telkom University di setiap halaman, logo Satgas PPK di
// halaman pertama, delapan bagian bernomor, dan tabel rincian kronologi.

// BAPPerson adalah identitas satu pihak. Relation berarti "hubungan dengan
// korban" untuk pelapor dan "hubungan dengan terlapor" untuk korban.
type BAPPerson struct {
	Name     string
	Gender   string
	IDNumber string
	Unit     string
	Relation string
	Campus   string
	Phone    string
	Birth    string
}

// BAPChronology adalah satu baris tabel rincian kejadian.
type BAPChronology struct {
	Time        string
	Description string
}

// BAPData adalah isi berita acara pengaduan.
type BAPData struct {
	CaseNumber string
	Number     string
	Subject    string

	Reporter BAPPerson
	Accused  []BAPPerson
	Victims  []BAPPerson

	IncidentDate     string
	IncidentLocation string
	IncidentTime     string
	ViolenceTypes    string
	Chronology       []BAPChronology

	EvidenceTypes string
	EvidenceNote  string

	ReportedElsewhere bool
	ReportedTo        string
	Efforts           string

	Expectation string

	ReporterName   string
	Author         string
	Attachments    string
	AcknowledgedBy string
}

const (
	bapLeft    = 72.0 // margin 1440 twip
	bapRight   = pageWidth - 72.0
	bapBullet  = bapLeft + 18
	bapText    = bapLeft + 36 // indentasi daftar 720 twip
	bapColon   = 252.0        // posisi titik dua pada template
	bapSize    = 11.0
	bapLeading = 15.5
	bapGap     = 10.0
	// Baris kosong minimal tabel kronologi agar bisa dilengkapi tangan.
	bapMinChronologyRows = 3
)

var (
	//go:embed assets/bap-latar.jpg
	bapBackgroundJPG []byte
	//go:embed assets/bap-logo-satgas.jpg
	bapLogoJPG []byte

	bapAssetsOnce sync.Once
	bapAssetsErr  error
	bapBackground *pdfImage
	bapLogo       *pdfImage
)

func loadBAPAssets() error {
	bapAssetsOnce.Do(func() {
		if bapBackground, bapAssetsErr = loadJPEG("ImLatar", bapBackgroundJPG); bapAssetsErr != nil {
			return
		}
		bapLogo, bapAssetsErr = loadJPEG("ImSatgas", bapLogoJPG)
	})
	return bapAssetsErr
}

var bapLayout = layout{
	left:  bapLeft,
	right: bapRight,
	top:   88,
	limit: 728, // di atas alamat kampus pada latar
	decorate: func(r *renderer, pageIndex int) {
		r.doc.drawImage(bapBackground, 0, 0, pageWidth, pageHeight)
		if pageIndex == 0 {
			r.doc.drawImage(bapLogo, 29.1, 24, 156.2, 74.1)
		}
	},
}

// BAPFileName adalah nama berkas berita acara untuk sebuah kasus.
func BAPFileName(caseNumber string) string {
	name := FileName(caseNumber)
	return strings.Replace(name, "Surat-Tugas", "Berita-Acara-Pengaduan", 1)
}

// RenderBAP menghasilkan PDF berita acara pengaduan.
func RenderBAP(d BAPData) ([]byte, error) {
	if err := loadBAPAssets(); err != nil {
		return nil, err
	}
	r := newRenderer("Berita Acara Pengaduan "+d.CaseNumber, bapLayout)

	r.y += 4
	r.centered("BERITA ACARA PENGADUAN PPKPT", fontBold, 13, false)
	for _, line := range []string{
		"Telkom University",
		"Direktorat Kemahasiswaan, Karir, dan Alumni",
		"Nomor: " + d.Number,
		"Perihal: " + d.Subject,
	} {
		r.y -= 3
		r.centered(line, fontBold, 10, false)
	}
	r.y += bapGap

	// 1. Identitas Pelapor.
	r.heading("1. Identitas Pelapor")
	r.person(d.Reporter, "Hubungan dengan Korban")

	// 2. Identitas Terlapor (bisa lebih dari satu).
	r.heading("2. Identitas Terlapor")
	r.people(d.Accused, "Terlapor", "")

	// 3. Identitas Korban.
	r.heading("3. Identitas Korban")
	r.people(d.Victims, "Korban", "Hubungan dengan Terlapor")

	// 4. Kronologi Kejadian.
	r.heading("4. Kronologi Kejadian")
	r.item("Tanggal Kejadian", d.IncidentDate)
	r.item("Lokasi Kejadian", d.IncidentLocation)
	r.item("Waktu Kejadian", d.IncidentTime)
	r.item("Jenis Kekerasan yang Dilakukan", d.ViolenceTypes)
	r.bulletText("Rincian Kejadian:")
	r.y += 6
	rows := make([][]string, 0, len(d.Chronology))
	for i, c := range d.Chronology {
		rows = append(rows, []string{fmt.Sprintf("%d.", i+1), c.Time, c.Description})
	}
	for len(rows) < bapMinChronologyRows {
		rows = append(rows, []string{fmt.Sprintf("%d.", len(rows)+1), "", ""})
	}
	width := bapRight - bapLeft
	r.table([]float64{32, 112, width - 32 - 112}, []string{"No", "Waktu", "Kronologis"}, rows, 10)
	r.y += bapGap

	// 5. Bukti yang Dilampirkan.
	r.heading("5. Bukti yang Dilampirkan")
	r.block("Jenis Bukti (Chat/Email/Rekaman/Foto, dll):", d.EvidenceTypes)
	r.block("Penjelasan Singkat Bukti:", d.EvidenceNote)

	// 6. Tindakan yang Telah Dilakukan.
	r.heading("6. Tindakan yang Telah Dilakukan")
	answer := "Tidak"
	if d.ReportedElsewhere {
		answer = "Ya"
	}
	r.bulletText("Apakah sudah melapor ke pihak lain? " + answer)
	r.paragraphAt(bapText, "Jika Ya, sebutkan pihak yang dihubungi: "+d.ReportedTo, fontRegular, bapSize, bapLeading, false)
	r.y += 4
	r.block("Upaya yang telah dilakukan pelapor:", d.Efforts)

	// 7. Harapan Pelapor.
	r.heading("7. Harapan Pelapor")
	r.block("Harapan terhadap penanganan kasus:", d.Expectation)

	// 8. Pernyataan Pelapor: blok tanda tangan tidak dipotong.
	r.ensureSpace(bapLeading*12 + 110)
	r.heading("8. Pernyataan Pelapor")
	r.paragraphAt(bapLeft, "Saya yang bertanda tangan di bawah ini menyatakan bahwa informasi yang saya berikan "+
		"adalah benar adanya sesuai dengan pengetahuan saya.", fontRegular, bapSize, bapLeading, false)
	r.y += 6
	r.paragraphAt(bapLeft, "Nama Pelapor: "+d.ReporterName, fontRegular, bapSize, bapLeading, false)
	r.y += 40 // ruang tanda tangan pelapor
	r.paragraphAt(bapLeft, "Pembuat Laporan: "+d.Author, fontRegular, bapSize, bapLeading, false)
	r.y += 8
	r.doc.line(bapLeft, r.y, bapRight, r.y, 0.6)
	r.y += 18
	r.paragraphAt(bapLeft, "Lampiran", fontRegular, bapSize, bapLeading, false)
	if strings.TrimSpace(d.Attachments) != "" {
		r.paragraphAt(bapLeft, d.Attachments, fontRegular, bapSize, bapLeading, false)
	}
	r.y += 8
	r.paragraphAt(bapLeft, "Mengetahui,", fontRegular, bapSize, bapLeading, false)
	r.y += 40 // ruang tanda tangan
	r.labelValue(bapLeft, bapLeft+72, "Nama", d.AcknowledgedBy, fontRegular, fontRegular, bapSize, bapLeading)

	return r.doc.bytes()
}

// heading menulis judul bagian bernomor; judul tidak boleh sendirian di
// bawah halaman.
func (r *renderer) heading(title string) {
	r.ensureSpace(bapLeading * 4)
	r.y += 4
	r.paragraphAt(bapLeft, title, fontBold, bapSize, bapLeading, false)
	r.y += 6
}

// bullet menggambar titik daftar pada baris yang baru saja ditulis.
func (r *renderer) bullet(y float64) {
	r.doc.text(bapBullet, y, fontRegular, bapSize, "\u2022", 0)
}

// item menulis butir "Label : nilai".
func (r *renderer) item(label, value string) {
	before := r.pages
	start := r.y
	r.labelValue(bapText, bapColon, label, value, fontRegular, fontRegular, bapSize, bapLeading)
	// Titik daftar sejajar baris pertama butir.
	if r.pages == before {
		r.bullet(start + bapLeading)
	} else {
		r.bullet(r.lay.top + bapLeading)
	}
}

// bulletText menulis butir berisi teks bebas.
func (r *renderer) bulletText(text string) {
	r.ensureSpace(bapLeading)
	r.bullet(r.y + bapLeading)
	r.paragraphAt(bapText, text, fontRegular, bapSize, bapLeading, false)
}

// block menulis butir berlabel dengan isi panjang di bawahnya.
func (r *renderer) block(label, value string) {
	r.bulletText(label)
	if strings.TrimSpace(value) != "" {
		r.paragraphAt(bapText, value, fontRegular, bapSize, bapLeading, true)
	} else {
		r.y += bapLeading // ruang kosong untuk diisi tangan
	}
	r.y += 6
}

// person menulis identitas satu pihak. relationLabel kosong berarti baris
// hubungan tidak ditampilkan.
func (r *renderer) person(p BAPPerson, relationLabel string) {
	r.item("Nama Lengkap", p.Name)
	r.item("Jenis Kelamin", p.Gender)
	r.item("NIM/NIP/NIK", p.IDNumber)
	r.item("Jurusan/Fakultas/Unit Kerja", p.Unit)
	if relationLabel != "" {
		r.item(relationLabel, p.Relation)
	}
	r.item("Asal Kampus", p.Campus)
	r.item("Nomor WA", p.Phone)
	r.item("Tempat, Tanggal Lahir", p.Birth)
	r.y += bapGap
}

// people menulis beberapa pihak; bila lebih dari satu, tiap pihak diberi
// sub-judul. Daftar kosong tetap menampilkan satu blok kosong.
func (r *renderer) people(list []BAPPerson, noun, relationLabel string) {
	if len(list) == 0 {
		list = []BAPPerson{{}}
	}
	for i, p := range list {
		if len(list) > 1 {
			r.ensureSpace(bapLeading * 4)
			r.paragraphAt(bapLeft+18, fmt.Sprintf("%s %d", noun, i+1), fontBold, bapSize, bapLeading, false)
		}
		r.person(p, relationLabel)
	}
}
