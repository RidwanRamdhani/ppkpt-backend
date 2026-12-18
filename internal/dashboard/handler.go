package dashboard

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/RidwanRamdhani/ppkpt-backend/internal/auth"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/platform/httpx"
)

// Backend adalah operasi dashboard yang dibutuhkan handler. *Service
// memenuhinya; interface sempit ini memudahkan pengujian HTTP tanpa database.
type Backend interface {
	Summary(ctx context.Context, actor Actor, f Filter) (SummaryResponse, error)
	Distribution(ctx context.Context, actor Actor, f Filter) (DistributionResponse, error)
	Workload(ctx context.Context, actor Actor) (WorkloadResponse, error)
}

// Handler melayani endpoint dashboard (M08).
type Handler struct {
	backend Backend
	logger  *slog.Logger
	now     func() time.Time
}

// NewHandler membuat handler dashboard. logger boleh nil. now dapat diganti
// pada pengujian untuk memastikan periode default deterministik.
func NewHandler(backend Backend, logger *slog.Logger) *Handler {
	if logger == nil {
		logger = slog.Default()
	}
	return &Handler{backend: backend, logger: logger, now: time.Now}
}

// Summary menangani GET /api/dashboard/summary.
func (h *Handler) Summary(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(r)
	if !ok {
		httpx.WriteError(w, httpx.ErrUnauthorized())
		return
	}

	filter, appErr := ParseFilter(r.URL.Query(), h.now())
	if appErr != nil {
		httpx.WriteError(w, appErr)
		return
	}

	resp, err := h.backend.Summary(r.Context(), actor, filter)
	if err != nil {
		h.writeServiceError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

// Distribution menangani GET /api/dashboard/distribution.
func (h *Handler) Distribution(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(r)
	if !ok {
		httpx.WriteError(w, httpx.ErrUnauthorized())
		return
	}

	filter, appErr := ParseFilter(r.URL.Query(), h.now())
	if appErr != nil {
		httpx.WriteError(w, appErr)
		return
	}

	resp, err := h.backend.Distribution(r.Context(), actor, filter)
	if err != nil {
		h.writeServiceError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

// Workload menangani GET /api/dashboard/workload.
func (h *Handler) Workload(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(r)
	if !ok {
		httpx.WriteError(w, httpx.ErrUnauthorized())
		return
	}

	resp, err := h.backend.Workload(r.Context(), actor)
	if err != nil {
		h.writeServiceError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, resp)
}

// actorFrom mengambil identitas petugas dari context. Middleware auth sudah
// memastikan principal ada; pemeriksaan ulang mencegah handler dipakai tanpa
// middleware.
func actorFrom(r *http.Request) (Actor, bool) {
	p, ok := auth.PrincipalFrom(r.Context())
	if !ok {
		return Actor{}, false
	}
	return Actor{UserID: p.UserID, Role: p.Role}, true
}

// writeServiceError memetakan error layanan ke respons HTTP. Detail teknis
// hanya masuk log server (NFR-23).
func (h *Handler) writeServiceError(w http.ResponseWriter, r *http.Request, err error) {
	appErr := httpx.FromError(err)
	if appErr.Status >= http.StatusInternalServerError {
		h.logger.Error("gagal memproses dashboard",
			"request_id", httpx.IDFromContext(r.Context()),
			"err", err)
	}
	httpx.WriteError(w, appErr)
}

// Pastikan *Service memenuhi Backend.
var _ Backend = (*Service)(nil)
