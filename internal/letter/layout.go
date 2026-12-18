package letter

import "strings"

// layout menentukan area tulis dan hiasan setiap halaman sebuah dokumen.
type layout struct {
	left, right float64 // batas kiri/kanan teks (pt dari kiri)
	top         float64 // posisi awal kursor setiap halaman
	limit       float64 // batas bawah teks
	// decorate menggambar kop/footer; pageIndex dimulai dari 0.
	decorate func(r *renderer, pageIndex int)
}

// renderer menyimpan posisi kursor vertikal (y = baseline baris terakhir).
type renderer struct {
	doc   *pdfDoc
	lay   layout
	y     float64
	pages int
}

func newRenderer(title string, lay layout) *renderer {
	r := &renderer{doc: newPDF(title), lay: lay}
	r.newPage()
	return r
}

func (r *renderer) width() float64 { return r.lay.right - r.lay.left }

func (r *renderer) newPage() {
	r.doc.addPage()
	if r.lay.decorate != nil {
		r.lay.decorate(r, r.pages)
	}
	r.pages++
	r.y = r.lay.top
}

// ensureSpace pindah halaman bila sisa ruang kurang dari h.
func (r *renderer) ensureSpace(h float64) {
	if r.y+h > r.lay.limit {
		r.newPage()
	}
}

// nextLine memajukan kursor satu baris dan mengembalikan baseline baris itu.
func (r *renderer) nextLine(leading float64) float64 {
	r.ensureSpace(leading)
	r.y += leading
	return r.y
}

func (r *renderer) centered(s string, font fontID, size float64, underline bool) {
	y := r.nextLine(size + 6)
	w := textWidth(s, font, size)
	x := r.lay.left + (r.width()-w)/2
	r.doc.text(x, y, font, size, s, 0)
	if underline {
		r.doc.line(x, y+1.6, x+w, y+1.6, 0.7)
	}
}

func (r *renderer) lineText(x float64, s string, font fontID, size float64, underline bool) {
	y := r.nextLine(bodyLeading)
	r.doc.text(x, y, font, size, s, 0)
	if underline {
		w := textWidth(s, font, size)
		r.doc.line(x, y+1.6, x+w, y+1.6, 0.7)
	}
}

// labelValue menulis "label<tab>: nilai" dengan nilai dipenggal di kolom
// nilai. Label yang panjang dipenggal di kolom label.
func (r *renderer) labelValue(x, colon float64, label, value string, labelFont, valueFont fontID, size, leading float64) {
	labelLines := wrap(label, labelFont, size, colon-x-4)
	// Baris baru pada nilai dipertahankan (mis. daftar beberapa kejadian).
	var valueLines []string
	for _, part := range strings.Split(value, "\n") {
		valueLines = append(valueLines, wrap(part, valueFont, size, r.lay.right-(colon+8))...)
	}
	// Titik dua dan nilai dimulai pada baris terakhir label, seperti
	// template yang memakai tab.
	offset := len(labelLines) - 1
	rows := len(labelLines)
	if offset+len(valueLines) > rows {
		rows = offset + len(valueLines)
	}
	r.ensureSpace(leading * float64(rows))
	for i := 0; i < rows; i++ {
		y := r.nextLine(leading)
		if i < len(labelLines) {
			r.doc.text(x, y, labelFont, size, labelLines[i], 0)
		}
		if i == offset {
			r.doc.text(colon, y, labelFont, size, ":", 0)
		}
		if j := i - offset; j >= 0 && j < len(valueLines) {
			r.doc.text(colon+8, y, valueFont, size, valueLines[j], 0)
		}
	}
}

// paragraph menulis teks selebar area tulis. justify meratakan kiri-kanan
// kecuali baris terakhir.
func (r *renderer) paragraph(s string, font fontID, justify bool) {
	r.paragraphAt(r.lay.left, s, font, bodySize, bodyLeading, justify)
}

// paragraphAt menulis teks mulai dari x sampai batas kanan. Baris kosong
// pada s menjadi pemisah paragraf.
func (r *renderer) paragraphAt(x float64, s string, font fontID, size, leading float64, justify bool) {
	width := r.lay.right - x
	for _, para := range strings.Split(s, "\n") {
		lines := wrap(para, font, size, width)
		for i, line := range lines {
			y := r.nextLine(leading)
			spacing := 0.0
			if justify && i < len(lines)-1 {
				if spaces := strings.Count(line, " "); spaces > 0 {
					spacing = (width - textWidth(line, font, size)) / float64(spaces)
				}
			}
			r.doc.text(x, y, font, size, line, spacing)
		}
	}
}

const (
	cellPadX       = 5.0
	cellLeading    = 12.5
	cellPadTop     = 4.0
	cellPadBottom  = 5.0
	tableLineWidth = 0.6
)

// table menggambar tabel bergaris. Kolom pertama (nomor) rata tengah. Baris
// yang tidak muat dipindah ke halaman baru beserta header tabel.
func (r *renderer) table(columns []float64, header []string, rows [][]string, size float64) {
	r.tableRow(columns, header, header, fontBold, size, true)
	for _, row := range rows {
		r.tableRow(columns, header, row, fontRegular, size, false)
	}
}

func (r *renderer) tableRow(columns []float64, header, cells []string, font fontID, size float64, isHeader bool) {
	wrapped := make([][]string, len(columns))
	maxLines := 1
	for i := range columns {
		cell := ""
		if i < len(cells) {
			cell = cells[i]
		}
		// Baris baru di dalam sel dipertahankan.
		for _, part := range strings.Split(cell, "\n") {
			wrapped[i] = append(wrapped[i], wrap(part, font, size, columns[i]-2*cellPadX)...)
		}
		if len(wrapped[i]) > maxLines {
			maxLines = len(wrapped[i])
		}
	}
	height := cellPadTop + float64(maxLines)*cellLeading + cellPadBottom - 2

	if r.y+height > r.lay.limit {
		r.newPage()
		if !isHeader {
			r.tableRow(columns, header, header, fontBold, size, true)
		}
	}

	top := r.y
	x := r.lay.left
	for i, lines := range wrapped {
		r.doc.rect(x, top, columns[i], height, tableLineWidth)
		for j, line := range lines {
			tx := x + cellPadX
			if i == 0 {
				tx = x + (columns[i]-textWidth(line, font, size))/2
			}
			r.doc.text(tx, top+cellPadTop+float64(j+1)*cellLeading-3, font, size, line, 0)
		}
		x += columns[i]
	}
	r.y = top + height
}

// wrap memecah s menjadi baris yang lebarnya tidak melebihi max. Kata yang
// lebih panjang dari satu baris dipotong per karakter.
func wrap(s string, font fontID, size, max float64) []string {
	words := strings.Fields(s)
	if len(words) == 0 {
		return []string{""}
	}
	var (
		lines   []string
		current string
	)
	for _, word := range words {
		for textWidth(word, font, size) > max {
			cut := len([]rune(word))
			for cut > 1 && textWidth(string([]rune(word)[:cut]), font, size) > max {
				cut--
			}
			if current != "" {
				lines = append(lines, current)
				current = ""
			}
			lines = append(lines, string([]rune(word)[:cut]))
			word = string([]rune(word)[cut:])
		}
		if word == "" {
			continue
		}
		candidate := word
		if current != "" {
			candidate = current + " " + word
		}
		if textWidth(candidate, font, size) <= max {
			current = candidate
			continue
		}
		if current != "" {
			lines = append(lines, current)
		}
		current = word
	}
	if current != "" {
		lines = append(lines, current)
	}
	if len(lines) == 0 {
		return []string{""}
	}
	return lines
}
