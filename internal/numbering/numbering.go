// Package numbering mengelola nomor surat resmi yang diterbitkan sistem.
//
// Nomor berformat "NNN/JENIS/PPKPT/BULAN-ROMAWI/TAHUN", mis.
// "001/ST/PPKPT/XII/2026". Urutan direset per tahun (WIB); bulan Romawi
// mengikuti bulan terbit. Nomor yang sudah terbit tidak pernah dipakai ulang.
package numbering

import (
	"context"
	"fmt"
	"time"

	"github.com/RidwanRamdhani/ppkpt-backend/internal/deadline"
	"github.com/jackc/pgx/v5"
)

// Jenis dokumen yang bernomor otomatis.
const (
	KindAssignmentLetter = "ST"
	KindMinutes          = "BAP"
)

// Placeholder adalah nomor yang dicetak pada pratinjau sebelum dokumen
// disimpan; nomor sebenarnya diterbitkan sistem saat simpan.
const Placeholder = "(diterbitkan otomatis saat disimpan)"

var monthRoman = [...]string{"I", "II", "III", "IV", "V", "VI", "VII", "VIII", "IX", "X", "XI", "XII"}

// Querier adalah koneksi database yang dipenuhi pool maupun transaksi.
type Querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Next mengalokasikan nomor urut berikutnya untuk jenis dokumen pada tahun
// berjalan (WIB), lalu memformatnya. Alokasi harus berjalan di dalam transaksi
// yang sama dengan penyimpanan dokumen agar nomor ikut rollback bila
// penyimpanan gagal (tidak ada nomor bolong karena kegagalan teknis).
func Next(ctx context.Context, q Querier, kind string, now time.Time) (string, error) {
	local := now.In(deadline.Jakarta)
	var seq int
	if err := q.QueryRow(ctx, `
		INSERT INTO letter_sequences (kind, period, last_value)
		VALUES ($1, $2, 1)
		ON CONFLICT (kind, period)
		DO UPDATE SET last_value = letter_sequences.last_value + 1
		RETURNING last_value`, kind, local.Year()).Scan(&seq); err != nil {
		return "", fmt.Errorf("numbering: alokasi nomor %s: %w", kind, err)
	}
	return Format(seq, kind, local), nil
}

// Format menyusun nomor dari nomor urut, jenis, dan waktu terbit (WIB).
func Format(seq int, kind string, at time.Time) string {
	local := at.In(deadline.Jakarta)
	return fmt.Sprintf("%03d/%s/PPKPT/%s/%d", seq, kind, monthRoman[local.Month()-1], local.Year())
}
