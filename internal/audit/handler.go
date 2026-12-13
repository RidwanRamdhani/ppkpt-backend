package audit

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/RidwanRamdhani/ppkpt-backend/internal/platform/httpx"
)

const (
	defaultAuditPageSize = 25
	maxAuditPageSize     = 100
)

// Handler melayani endpoint baca audit log (khusus admin, revisi #9).
type Handler struct {
	reader *Reader
}

// NewHandler membuat Handler audit log.
func NewHandler(reader *Reader) *Handler { return &Handler{reader: reader} }

var auditEntities = map[string]struct{}{
	"report":         {},
	"user":           {},
	"evidence":       {},
	"stage_deadline": {},
}

// List menangani GET /api/admin/audit-logs. viewerID adalah admin yang membuka
// halaman; aksinya ikut dicatat sebagai AUDIT_VIEWED.
func (h *Handler) List(w http.ResponseWriter, r *http.Request, viewerID int64) {
	filter, appErr := parseFilter(r)
	if appErr != nil {
		httpx.WriteError(w, appErr)
		return
	}

	page, err := h.reader.List(r.Context(), filter)
	if err != nil {
		httpx.WriteError(w, httpx.FromError(err))
		return
	}

	// Membuka log pengawasan ikut diaudit (best-effort).
	_ = NewService().Log(r.Context(), h.reader.pool, Event{
		ActorType: ActorUser,
		UserID:    &viewerID,
		Action:    ActionAuditViewed,
		Entity:    "audit_log",
	})

	httpx.WriteJSON(w, http.StatusOK, page)
}

// Actions menangani GET /api/admin/audit-logs/actions.
func (h *Handler) Actions(w http.ResponseWriter, r *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": AllActions()})
}

var jakarta = time.FixedZone("WIB", 7*60*60)

func parseFilter(r *http.Request) (Filter, *httpx.AppError) {
	q := r.URL.Query()
	f := Filter{Page: 1, PageSize: defaultAuditPageSize}
	fields := make(map[string]string)

	if raw := strings.TrimSpace(q.Get("username")); raw != "" {
		if len(raw) > 120 {
			fields["username"] = "Maksimal 120 karakter."
		} else {
			f.Username = raw
		}
	}

	if raw := strings.TrimSpace(q.Get("action")); raw != "" {
		if !KnownAction(raw) {
			fields["action"] = "Aksi tidak dikenal."
		} else {
			f.Action = raw
		}
	}

	if raw := strings.TrimSpace(q.Get("entity")); raw != "" {
		if _, ok := auditEntities[raw]; !ok {
			fields["entity"] = "Entitas tidak dikenal."
		} else {
			f.Entity = raw
		}
	}

	if raw := strings.TrimSpace(q.Get("entity_id")); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			fields["entity_id"] = "ID entitas harus bilangan bulat positif."
		} else {
			f.EntityID = &id
		}
	}

	if raw := strings.TrimSpace(q.Get("date_from")); raw != "" {
		t, err := time.ParseInLocation("2006-01-02", raw, jakarta)
		if err != nil {
			fields["date_from"] = "Tanggal awal tidak valid (YYYY-MM-DD)."
		} else {
			f.From = &t
		}
	}

	if raw := strings.TrimSpace(q.Get("date_to")); raw != "" {
		t, err := time.ParseInLocation("2006-01-02", raw, jakarta)
		if err != nil {
			fields["date_to"] = "Tanggal akhir tidak valid (YYYY-MM-DD)."
		} else {
			end := t.AddDate(0, 0, 1)
			f.To = &end
		}
	}

	if f.From != nil && f.To != nil && !f.From.Before(*f.To) {
		fields["date_to"] = "Tanggal akhir tidak boleh sebelum tanggal awal."
	}

	if raw := strings.TrimSpace(q.Get("page")); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 1 {
			fields["page"] = "Halaman harus bilangan bulat minimal 1."
		} else {
			f.Page = v
		}
	}

	if raw := strings.TrimSpace(q.Get("page_size")); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v < 1 || v > maxAuditPageSize {
			fields["page_size"] = "Ukuran halaman harus 1 sampai 100."
		} else {
			f.PageSize = v
		}
	}

	if len(fields) > 0 {
		appErr := httpx.ErrValidation("Parameter daftar audit tidak valid.")
		appErr.Fields = fields
		return Filter{}, appErr
	}
	return f, nil
}
