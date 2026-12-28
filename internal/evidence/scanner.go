package evidence

import (
	"context"
	"fmt"
	"io"

	"github.com/RidwanRamdhani/ppkpt-backend/internal/platform/httpx"
)

// malwareRejectionMessage adalah pesan generik 422 untuk klien. Nama signature
// tidak dibocorkan ke respons; detailnya hanya di log dan audit.
const malwareRejectionMessage = "Berkas terdeteksi berbahaya dan ditolak."

// Scanner memeriksa isi berkas untuk mendeteksi malware.
//
// Scan mengembalikan clean=true bila berkas aman. signature terisi bila
// clean=false. err berarti scanner tidak dapat memeriksa berkas (mis. clamd
// tidak terjangkau); pemanggil memutuskan fail-open (keputusan D38).
type Scanner interface {
	Scan(ctx context.Context, r io.Reader) (clean bool, signature string, err error)
}

// NoopScanner melaporkan semua berkas bersih. Dipakai bila CLAMAV_ADDR kosong
// agar pengembangan dan unit test tidak membutuhkan clamd.
type NoopScanner struct{}

// Scan memenuhi kontrak Scanner dan selalu menganggap berkas bersih.
func (NoopScanner) Scan(context.Context, io.Reader) (bool, string, error) {
	return true, "", nil
}

// MalwareError menandai berkas yang terdeteksi mengandung signature berbahaya.
// Handler memetakannya menjadi HTTP 422 dan audit EVIDENCE_REJECTED.
type MalwareError struct {
	FileName  string
	Signature string
}

func (e *MalwareError) Error() string {
	return fmt.Sprintf("berkas %q terdeteksi berbahaya (%s)", e.FileName, e.Signature)
}

// ErrMalwareRejected membuat AppError 422 dengan pesan generik.
func ErrMalwareRejected() *httpx.AppError {
	appErr := httpx.ErrValidation(malwareRejectionMessage)
	appErr.Fields = map[string]string{"evidences": malwareRejectionMessage}
	return appErr
}
