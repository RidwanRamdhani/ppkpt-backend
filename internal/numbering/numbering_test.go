package numbering

import (
	"testing"
	"time"

	"github.com/RidwanRamdhani/ppkpt-backend/internal/deadline"
)

func TestFormat(t *testing.T) {
	tests := []struct {
		name string
		seq  int
		kind string
		at   time.Time
		want string
	}{
		{"surat tugas desember", 1, KindAssignmentLetter, time.Date(2026, time.December, 17, 9, 0, 0, 0, deadline.Jakarta), "001/ST/PPKPT/XII/2026"},
		{"berita acara januari", 12, KindMinutes, time.Date(2027, time.January, 2, 8, 0, 0, 0, deadline.Jakarta), "012/BAP/PPKPT/I/2027"},
		{"lebih dari 999", 1000, KindMinutes, time.Date(2026, time.August, 1, 0, 0, 0, 0, deadline.Jakarta), "1000/BAP/PPKPT/VIII/2026"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Format(tt.seq, tt.kind, tt.at); got != tt.want {
				t.Errorf("Format = %q, ingin %q", got, tt.want)
			}
		})
	}
}

// Batas tahun dihitung dalam WIB: 31 Des 23.30 UTC sudah 1 Januari berikutnya.
func TestFormatMemakaiBulanWIB(t *testing.T) {
	utc := time.Date(2026, time.December, 31, 20, 0, 0, 0, time.UTC) // 1 Jan 03.00 WIB
	if got := Format(1, KindAssignmentLetter, utc); got != "001/ST/PPKPT/I/2027" {
		t.Errorf("Format WIB = %q", got)
	}
}
