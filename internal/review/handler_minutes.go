package review

import (
	"context"
	"log/slog"
	"mime"
	"net/http"
	"strconv"

	"github.com/RidwanRamdhani/ppkpt-backend/internal/platform/httpx"
)

// MinutesBackend adalah operasi berita acara yang dibutuhkan MinutesHandler.
type MinutesBackend interface {
	MinutesDraft(ctx context.Context, actor Actor, reportID int64, fresh bool) (MinutesInput, error)
	PreviewMinutes(ctx context.Context, actor Actor, reportID int64, input MinutesInput) ([]byte, string, error)
	SaveMinutes(ctx context.Context, actor Actor, reportID int64, input MinutesInput, ip string) (MinutesResult, error)
}

// MinutesHandler melayani endpoint generate Berita Acara Pengaduan.
type MinutesHandler struct {
	backend MinutesBackend
	logger  *slog.Logger
}

// NewMinutesHandler membuat handler berita acara. logger boleh nil.
func NewMinutesHandler(backend MinutesBackend, logger *slog.Logger) *MinutesHandler {
	if logger == nil {
		logger = slog.Default()
	}
	return &MinutesHandler{backend: backend, logger: logger}
}

// Draft menangani GET /api/cases/{id}/minutes/draft. ?fresh=1 menyusun ulang
// draf dari data kasus, mengabaikan isian berita acara terakhir.
func (h *MinutesHandler) Draft(w http.ResponseWriter, r *http.Request) {
	actor, reportID, ok := h.request(w, r)
	if !ok {
		return
	}
	draft, err := h.backend.MinutesDraft(r.Context(), actor, reportID, r.URL.Query().Get("fresh") == "1")
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, draft)
}

// Preview menangani POST /api/cases/{id}/minutes/preview (PDF, tanpa simpan).
func (h *MinutesHandler) Preview(w http.ResponseWriter, r *http.Request) {
	actor, reportID, ok := h.request(w, r)
	if !ok {
		return
	}
	var input MinutesInput
	if err := httpx.ReadJSON(w, r, &input); err != nil {
		httpx.WriteError(w, err)
		return
	}
	pdf, filename, err := h.backend.PreviewMinutes(r.Context(), actor, reportID, input)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("inline", map[string]string{"filename": filename}))
	w.Header().Set("Content-Length", strconv.Itoa(len(pdf)))
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(pdf) //nolint:gosec // G705: PDF dibangkitkan server, dikirim sebagai application/pdf + nosniff
}

// Save menangani POST /api/cases/{id}/minutes: PDF disimpan sebagai berkas
// BAI kasus.
func (h *MinutesHandler) Save(w http.ResponseWriter, r *http.Request) {
	actor, reportID, ok := h.request(w, r)
	if !ok {
		return
	}
	var input MinutesInput
	if err := httpx.ReadJSON(w, r, &input); err != nil {
		httpx.WriteError(w, err)
		return
	}
	result, err := h.backend.SaveMinutes(r.Context(), actor, reportID, input, clientIP(r))
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, result)
}

func (h *MinutesHandler) request(w http.ResponseWriter, r *http.Request) (Actor, int64, bool) {
	actor, ok := actorFrom(r)
	if !ok {
		httpx.WriteError(w, httpx.ErrUnauthorized())
		return Actor{}, 0, false
	}
	reportID, ok := pathReportID(w, r)
	return actor, reportID, ok
}

func (h *MinutesHandler) writeError(w http.ResponseWriter, r *http.Request, err error) {
	appErr := httpx.FromError(err)
	if appErr.Status >= http.StatusInternalServerError {
		h.logger.Error("gagal memproses berita acara",
			"request_id", httpx.IDFromContext(r.Context()),
			"err", err)
	}
	httpx.WriteError(w, appErr)
}

// Pastikan *Service memenuhi MinutesBackend.
var _ MinutesBackend = (*Service)(nil)
