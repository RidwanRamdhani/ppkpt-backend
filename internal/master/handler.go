package master

import (
	"net/http"

	"github.com/RidwanRamdhani/ppkpt-backend/internal/platform/httpx"
)

// Handler melayani endpoint baca master regulasi.
type Handler struct {
	svc *Service
}

// NewHandler membuat Handler master.
func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

func (h *Handler) writeList(w http.ResponseWriter, items any, err error) {
	if err != nil {
		httpx.WriteError(w, httpx.FromError(err))
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

// Regulations menangani GET /api/master/regulations.
func (h *Handler) Regulations(w http.ResponseWriter, r *http.Request) {
	items, err := h.svc.Regulations(r.Context())
	h.writeList(w, items, err)
}

// Violations menangani GET /api/master/violations.
func (h *Handler) Violations(w http.ResponseWriter, r *http.Request) {
	items, err := h.svc.Violations(r.Context())
	h.writeList(w, items, err)
}

// PublicViolations menangani GET /api/public/violations: katalog jenis dugaan
// beserta landasan hukum untuk form pelaporan portal (tanpa sesi, R14).
func (h *Handler) PublicViolations(w http.ResponseWriter, r *http.Request) {
	items, err := h.svc.PublicViolations(r.Context())
	if err != nil {
		httpx.WriteError(w, httpx.FromError(err))
		return
	}
	// Master per versi bersifat immutable; cache singkat aman dan mengurangi
	// beban endpoint publik.
	w.Header().Set("Cache-Control", "public, max-age=300")
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

// EthicsViolations menangani GET /api/master/ethics-violations.
func (h *Handler) EthicsViolations(w http.ResponseWriter, r *http.Request) {
	items, err := h.svc.EthicsViolations(r.Context())
	h.writeList(w, items, err)
}

// Factors menangani GET /api/master/factors?kind=.
func (h *Handler) Factors(w http.ResponseWriter, r *http.Request) {
	items, err := h.svc.Factors(r.Context(), r.URL.Query().Get("kind"))
	h.writeList(w, items, err)
}

// Sanctions menangani GET /api/master/sanctions?actor_role=&track=&level=.
func (h *Handler) Sanctions(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	items, err := h.svc.Sanctions(r.Context(), q.Get("actor_role"), q.Get("track"), q.Get("level"))
	h.writeList(w, items, err)
}

// Followups menangani GET /api/master/followups?outcome=.
func (h *Handler) Followups(w http.ResponseWriter, r *http.Request) {
	items, err := h.svc.Followups(r.Context(), r.URL.Query().Get("outcome"))
	h.writeList(w, items, err)
}
