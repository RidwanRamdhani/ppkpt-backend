package letter

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"image/color"
	"image/jpeg"
	"image/png"
	"strconv"
	"strings"
)

// Penulis PDF minimal untuk dokumen satu kolom: teks Helvetica (font standar
// PDF sehingga tidak perlu disematkan), garis, dan gambar PNG. Ditulis sendiri
// agar backend tidak membutuhkan dependensi atau binary tambahan (mis.
// LibreOffice) hanya untuk mencetak surat.
//
// Koordinat publik memakai titik (pt) dengan titik asal di kiri ATAS halaman,
// sama seperti cara berpikir tata letak surat. Konversi ke sistem PDF (asal di
// kiri bawah) dilakukan di dalam.

const (
	pageWidth  = 595.28 // A4
	pageHeight = 841.89
)

type fontID int

const (
	fontRegular fontID = iota
	fontBold
)

func (f fontID) resource() string {
	if f == fontBold {
		return "F2"
	}
	return "F1"
}

func (f fontID) widths() *[256]uint16 {
	if f == fontBold {
		return &helveticaBoldWidths
	}
	return &helveticaWidths
}

// pdfImage adalah gambar 8-bit yang siap disematkan: RGB terkompresi zlib
// (FlateDecode, dari PNG) atau JPEG apa adanya (DCTDecode).
type pdfImage struct {
	name       string
	width      int
	height     int
	data       []byte
	filter     string // "FlateDecode" atau "DCTDecode"
	colorSpace string // "DeviceRGB" atau "DeviceGray"
}

type pdfDoc struct {
	pages  []*bytes.Buffer
	images []*pdfImage
	title  string
}

func newPDF(title string) *pdfDoc {
	return &pdfDoc{title: title}
}

// addPage menambah halaman kosong dan menjadikannya halaman aktif.
func (d *pdfDoc) addPage() {
	d.pages = append(d.pages, &bytes.Buffer{})
}

func (d *pdfDoc) cur() *bytes.Buffer {
	if len(d.pages) == 0 {
		d.addPage()
	}
	return d.pages[len(d.pages)-1]
}

// registerImage menambahkan gambar ke dokumen (sekali per dokumen).
func (d *pdfDoc) registerImage(img *pdfImage) {
	for _, existing := range d.images {
		if existing == img {
			return
		}
	}
	d.images = append(d.images, img)
}

// drawImage menggambar img pada kotak (x, y, w, h) dengan y dari atas.
func (d *pdfDoc) drawImage(img *pdfImage, x, y, w, h float64) {
	d.registerImage(img)
	fmt.Fprintf(d.cur(), "q %s 0 0 %s %s %s cm /%s Do Q\n",
		num(w), num(h), num(x), num(pageHeight-y-h), img.name)
}

// text menulis s dengan baseline pada y (dari atas). wordSpacing > 0 dipakai
// untuk rata kiri-kanan.
func (d *pdfDoc) text(x, y float64, font fontID, size float64, s string, wordSpacing float64) {
	buf := d.cur()
	fmt.Fprintf(buf, "BT /%s %s Tf %s Tw %s %s Td (", font.resource(), num(size), num(wordSpacing), num(x), num(pageHeight-y))
	writeEscaped(buf, encodeWinAnsi(s))
	buf.WriteString(") Tj ET\n")
}

// line menggambar garis lurus hitam.
func (d *pdfDoc) line(x1, y1, x2, y2, width float64) {
	fmt.Fprintf(d.cur(), "%s w %s %s m %s %s l S\n",
		num(width), num(x1), num(pageHeight-y1), num(x2), num(pageHeight-y2))
}

// rect menggambar garis tepi persegi panjang (y dari atas).
func (d *pdfDoc) rect(x, y, w, h, width float64) {
	fmt.Fprintf(d.cur(), "%s w %s %s %s %s re S\n",
		num(width), num(x), num(pageHeight-y-h), num(w), num(h))
}

// textWidth menghitung lebar s dalam pt untuk font dan ukuran tertentu.
func textWidth(s string, font fontID, size float64) float64 {
	widths := font.widths()
	total := 0
	for _, b := range encodeWinAnsi(s) {
		total += int(widths[b])
	}
	return float64(total) * size / 1000
}

// bytes menyusun file PDF lengkap.
func (d *pdfDoc) bytes() ([]byte, error) {
	if len(d.pages) == 0 {
		d.addPage()
	}

	var out bytes.Buffer
	offsets := []int{0} // objek 0 tidak dipakai
	beginObj := func() int {
		offsets = append(offsets, out.Len())
		id := len(offsets) - 1
		fmt.Fprintf(&out, "%d 0 obj\n", id)
		return id
	}
	endObj := func() { out.WriteString("endobj\n") }

	out.WriteString("%PDF-1.4\n%\xe2\xe3\xcf\xd3\n")

	// Nomor objek tetap: 1 katalog, 2 pages, 3-4 font, lalu gambar, lalu
	// pasangan (page, content) per halaman, terakhir info.
	const catalogID, pagesID, fontRegID, fontBoldID = 1, 2, 3, 4
	imageBase := 5
	pageBase := imageBase + len(d.images)
	infoID := pageBase + 2*len(d.pages)

	beginObj()
	fmt.Fprintf(&out, "<< /Type /Catalog /Pages %d 0 R >>\n", pagesID)
	endObj()

	beginObj()
	kids := make([]string, len(d.pages))
	for i := range d.pages {
		kids[i] = fmt.Sprintf("%d 0 R", pageBase+2*i)
	}
	fmt.Fprintf(&out, "<< /Type /Pages /Kids [%s] /Count %d >>\n", strings.Join(kids, " "), len(d.pages))
	endObj()

	beginObj()
	out.WriteString("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>\n")
	endObj()
	beginObj()
	out.WriteString("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold /Encoding /WinAnsiEncoding >>\n")
	endObj()

	for _, img := range d.images {
		beginObj()
		fmt.Fprintf(&out, "<< /Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /%s /BitsPerComponent 8 /Filter /%s /Length %d >>\nstream\n",
			img.width, img.height, img.colorSpace, img.filter, len(img.data))
		out.Write(img.data)
		out.WriteString("\nendstream\n")
		endObj()
	}

	var xobjects strings.Builder
	for i, img := range d.images {
		fmt.Fprintf(&xobjects, "/%s %d 0 R ", img.name, imageBase+i)
	}

	for i, content := range d.pages {
		compressed, err := deflate(content.Bytes())
		if err != nil {
			return nil, err
		}
		beginObj()
		fmt.Fprintf(&out, "<< /Type /Page /Parent %d 0 R /MediaBox [0 0 %s %s] /Resources << /Font << /F1 %d 0 R /F2 %d 0 R >> /XObject << %s>> >> /Contents %d 0 R >>\n",
			pagesID, num(pageWidth), num(pageHeight), fontRegID, fontBoldID, xobjects.String(), pageBase+2*i+1)
		endObj()
		beginObj()
		fmt.Fprintf(&out, "<< /Filter /FlateDecode /Length %d >>\nstream\n", len(compressed))
		out.Write(compressed)
		out.WriteString("\nendstream\n")
		endObj()
	}

	beginObj()
	out.WriteString("<< /Title (")
	writeEscaped(&out, encodeWinAnsi(d.title))
	out.WriteString(") /Producer (PPKPT) >>\n")
	endObj()

	xref := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(offsets))
	for _, off := range offsets[1:] {
		fmt.Fprintf(&out, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root %d 0 R /Info %d 0 R >>\nstartxref\n%d\n%%%%EOF\n",
		len(offsets), catalogID, infoID, xref)
	return out.Bytes(), nil
}

// loadPNG mengubah PNG menjadi gambar RGB terkompresi. Kanal alfa
// dikomposisikan ke latar putih karena surat dicetak di atas kertas putih.
func loadPNG(name string, raw []byte) (*pdfImage, error) {
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("letter: decode %s: %w", name, err)
	}
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	rgb := make([]byte, 0, w*h*3)
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			r, g, b, a := img.At(x, y).RGBA()
			// RGBA() mengembalikan nilai premultiplied 16-bit.
			white := 0xffff - a
			rgb = append(rgb, byte(((r+white)>>8)&0xff), byte(((g+white)>>8)&0xff), byte(((b+white)>>8)&0xff))
		}
	}
	data, err := deflate(rgb)
	if err != nil {
		return nil, err
	}
	return &pdfImage{name: name, width: w, height: h, data: data, filter: "FlateDecode", colorSpace: "DeviceRGB"}, nil
}

// loadJPEG menyematkan JPEG tanpa decode ulang (DCTDecode). Hanya JPEG
// baseline RGB atau grayscale yang didukung, sesuai aset template.
func loadJPEG(name string, raw []byte) (*pdfImage, error) {
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("letter: decode %s: %w", name, err)
	}
	colorSpace := "DeviceRGB"
	switch cfg.ColorModel {
	case color.GrayModel:
		colorSpace = "DeviceGray"
	case color.YCbCrModel, color.RGBAModel:
	default:
		return nil, fmt.Errorf("letter: %s: model warna JPEG tidak didukung", name)
	}
	return &pdfImage{name: name, width: cfg.Width, height: cfg.Height, data: raw, filter: "DCTDecode", colorSpace: colorSpace}, nil
}

func deflate(raw []byte) ([]byte, error) {
	var buf bytes.Buffer
	zw, err := zlib.NewWriterLevel(&buf, zlib.BestCompression)
	if err != nil {
		return nil, err
	}
	if _, err := zw.Write(raw); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// num memformat angka tanpa nol berlebih agar stream ringkas.
func num(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func writeEscaped(buf *bytes.Buffer, s []byte) {
	for _, b := range s {
		switch b {
		case '(', ')', '\\':
			buf.WriteByte('\\')
			buf.WriteByte(b)
		default:
			buf.WriteByte(b)
		}
	}
}

// winAnsiExtra memetakan karakter Unicode yang berada di rentang 0x80-0x9F
// pada WinAnsiEncoding (cp1252).
var winAnsiExtra = map[rune]byte{
	'€': 0x80, '‚': 0x82, 'ƒ': 0x83, '„': 0x84, '…': 0x85, '†': 0x86, '‡': 0x87,
	'ˆ': 0x88, '‰': 0x89, 'Š': 0x8A, '‹': 0x8B, 'Œ': 0x8C, 'Ž': 0x8E, '‘': 0x91,
	'’': 0x92, '“': 0x93, '”': 0x94, '•': 0x95, '–': 0x96, '—': 0x97, '˜': 0x98,
	'™': 0x99, 'š': 0x9A, '›': 0x9B, 'œ': 0x9C, 'ž': 0x9E, 'Ÿ': 0x9F,
}

// encodeWinAnsi mengubah UTF-8 menjadi byte WinAnsi. Karakter kontrol menjadi
// spasi; karakter di luar WinAnsi diganti '?'.
func encodeWinAnsi(s string) []byte {
	out := make([]byte, 0, len(s))
	for _, r := range s {
		switch {
		case r < 0x20:
			out = append(out, ' ')
		case r < 0x7F:
			out = append(out, byte(r))
		case r >= 0xA0 && r <= 0xFF:
			out = append(out, byte(r))
		default:
			if b, ok := winAnsiExtra[r]; ok {
				out = append(out, b)
			} else {
				out = append(out, '?')
			}
		}
	}
	return out
}
