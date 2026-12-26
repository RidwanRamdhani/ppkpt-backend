package cases

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strconv"

	"github.com/RidwanRamdhani/ppkpt-backend/internal/platform/httpx"
)

// LetterBackend adalah operasi surat tugas yang dibutuhkan LetterHandler.
// Dipisah dari Backend agar penambahan fitur tidak mengubah kontrak handler
// kasus yang sudah ada.
type LetterBackend interface {
	PreviewLetter(ctx context.Context, actor Actor, reportID int64, input AssignInput) ([]byte, string, error)
	LatestLetter(ctx context.Context, actor Actor, reportID int64) (LetterSummary, error)
	LetterPDF(ctx context.Context, actor Actor, reportID int64, draft bool, ip string) ([]byte, string, error)
	LetterDefaults(ctx context.Context, actor Actor) (LetterDefaults, error)
	UploadSignedLetter(ctx context.Context, actor Actor, reportID int64, pdf []byte, filename, ip string) (LetterSummary, error)
	PendingLetters(ctx context.Context, actor Actor) (PendingLetterList, error)
}

// LetterHandler melayani endpoint Surat Tugas penugasan Satgas.
type LetterHandler struct {
	backend LetterBackend
	logger  *slog.Logger
}

// NewLetterHandler membuat handler surat tugas. logger boleh nil.
func NewLetterHandler(backend LetterBackend, logger *slog.Logger) *LetterHandler {
	if logger == nil {
		logger = slog.Default()
	}
	return &LetterHandler{backend: backend, logger: logger}
}

// Preview menangani POST /api/cases/{id}/assignment-letter/preview (admin).
// Body sama dengan POST /api/cases/{id}/assign; tidak ada data yang disimpan.
func (h *LetterHandler) Preview(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(r)
	if !ok {
		httpx.WriteError(w, httpx.ErrUnauthorized())
		return
	}
	reportID, ok := pathReportID(w, r)
	if !ok {
		return
	}

	var input AssignInput
	if err := httpx.ReadJSON(w, r, &input); err != nil {
		httpx.WriteError(w, err)
		return
	}
	pdf, filename, err := h.backend.PreviewLetter(r.Context(), actor, reportID, input)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writePDF(w, pdf, "Pratinjau-"+filename, true)
}

// Latest menangani GET /api/cases/{id}/assignment-letter (Satgas/admin).
func (h *LetterHandler) Latest(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(r)
	if !ok {
		httpx.WriteError(w, httpx.ErrUnauthorized())
		return
	}
	reportID, ok := pathReportID(w, r)
	if !ok {
		return
	}
	summary, err := h.backend.LatestLetter(r.Context(), actor, reportID)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, summary)
}

// Download menangani GET /api/cases/{id}/assignment-letter/pdf (Satgas/admin).
// ?inline=1 menampilkan PDF di browser; default berupa unduhan. ?draft=1
// (admin) mengunduh draf hasil generate untuk ditandatangani.
func (h *LetterHandler) Download(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(r)
	if !ok {
		httpx.WriteError(w, httpx.ErrUnauthorized())
		return
	}
	reportID, ok := pathReportID(w, r)
	if !ok {
		return
	}
	draft := r.URL.Query().Get("draft") == "1"
	pdf, filename, err := h.backend.LetterPDF(r.Context(), actor, reportID, draft, clientIP(r))
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writePDF(w, pdf, filename, r.URL.Query().Get("inline") == "1")
}

// Defaults menangani GET /api/admin/assignment-letter-defaults (admin).
func (h *LetterHandler) Defaults(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(r)
	if !ok {
		httpx.WriteError(w, httpx.ErrUnauthorized())
		return
	}
	defaults, err := h.backend.LetterDefaults(r.Context(), actor)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, defaults)
}

// UploadSigned menangani POST /api/cases/{id}/assignment-letter/signed
// (admin, multipart field "file"). Setelah tersimpan, surat dikirim ke Satgas.
func (h *LetterHandler) UploadSigned(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(r)
	if !ok {
		httpx.WriteError(w, httpx.ErrUnauthorized())
		return
	}
	reportID, ok := pathReportID(w, r)
	if !ok {
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, MaxSignedLetterBytes+multipartOverhead)
	if err := r.ParseMultipartForm(maxMultipartMemory); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeFieldError(w, "file", "Ukuran berkas maksimal 10 MB.")
			return
		}
		writeFieldError(w, "file", "Berkas tidak dapat dibaca.")
		return
	}
	defer func() {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
	}()

	file, header, err := r.FormFile("file")
	if err != nil {
		writeFieldError(w, "file", "Pilih berkas PDF surat tugas yang sudah ditandatangani.")
		return
	}
	defer func() { _ = file.Close() }()
	pdf, err := io.ReadAll(io.LimitReader(file, MaxSignedLetterBytes+1))
	if err != nil {
		writeFieldError(w, "file", "Berkas tidak dapat dibaca.")
		return
	}

	summary, err := h.backend.UploadSignedLetter(r.Context(), actor, reportID, pdf, header.Filename, clientIP(r))
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, summary)
}

// Pending menangani GET /api/admin/assignment-letters/pending (admin).
func (h *LetterHandler) Pending(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(r)
	if !ok {
		httpx.WriteError(w, httpx.ErrUnauthorized())
		return
	}
	list, err := h.backend.PendingLetters(r.Context(), actor)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, list)
}

func (h *LetterHandler) writeError(w http.ResponseWriter, r *http.Request, err error) {
	appErr := httpx.FromError(err)
	if appErr.Status >= http.StatusInternalServerError {
		h.logger.Error("gagal memproses surat tugas",
			"request_id", httpx.IDFromContext(r.Context()),
			"err", err)
	}
	httpx.WriteError(w, appErr)
}

// writePDF mengirim PDF dengan header aman. Dokumen bersifat rahasia sehingga
// tidak boleh disimpan cache bersama.
func writePDF(w http.ResponseWriter, pdf []byte, filename string, inline bool) {
	disposition := "attachment"
	if inline {
		disposition = "inline"
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": filename}))
	w.Header().Set("Content-Length", strconv.Itoa(len(pdf)))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(pdf) //nolint:gosec // G705: PDF dibangkitkan server, dikirim sebagai application/pdf + nosniff
}
