package cases

import (
	"net/http"

	"github.com/RidwanRamdhani/ppkpt-backend/internal/platform/httpx"
)

// Assign menangani POST /api/cases/{id}/assign (khusus admin, revisi #8).
func (h *Handler) Assign(w http.ResponseWriter, r *http.Request) {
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

	result, err := h.backend.Assign(r.Context(), actor, reportID, input, clientIP(r))
	if err != nil {
		h.writeServiceError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, result)
}

// ListAssignments menangani GET /api/cases/{id}/assignments (khusus admin).
func (h *Handler) ListAssignments(w http.ResponseWriter, r *http.Request) {
	actor, ok := actorFrom(r)
	if !ok {
		httpx.WriteError(w, httpx.ErrUnauthorized())
		return
	}
	reportID, ok := pathReportID(w, r)
	if !ok {
		return
	}

	list, err := h.backend.ListAssignments(r.Context(), actor, reportID)
	if err != nil {
		h.writeServiceError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, list)
}
