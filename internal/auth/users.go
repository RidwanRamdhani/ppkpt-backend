package auth

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/RidwanRamdhani/ppkpt-backend/internal/platform/httpx"
)

// UserOption adalah akun aktif yang aman ditampilkan pada dropdown admin
// (mis. memilih petugas Satgas untuk penugasan kasus).
type UserOption struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Username string `json:"username"`
	Role     string `json:"role"`
	// NIP dipakai untuk mengisi surat tugas; kosong bila belum diisi.
	NIP string `json:"nip"`
}

// ListUserOptions mengembalikan akun aktif, opsional difilter role.
func (s *Service) ListUserOptions(ctx context.Context, role string) ([]UserOption, error) {
	role = strings.ToUpper(strings.TrimSpace(role))
	if role != "" && !IsValidRole(role) {
		appErr := httpx.ErrValidation("Filter role tidak valid.")
		appErr.Fields = map[string]string{"role": "Role harus SATGAS, PEJABAT, atau ADMIN."}
		return nil, appErr
	}

	query := `SELECT id, name, username, role, COALESCE(nip, '') FROM users WHERE is_active`
	args := []any{}
	if role != "" {
		query += ` AND role = $1`
		args = append(args, role)
	}
	query += ` ORDER BY name, id`

	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("auth: baca daftar akun: %w", err)
	}
	defer rows.Close()

	items := make([]UserOption, 0, 8)
	for rows.Next() {
		var item UserOption
		if err := rows.Scan(&item.ID, &item.Name, &item.Username, &item.Role, &item.NIP); err != nil {
			return nil, fmt.Errorf("auth: baca daftar akun: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("auth: iterasi daftar akun: %w", err)
	}
	return items, nil
}

// ListUsers menangani GET /api/admin/users?role= (khusus admin).
func (h *Handler) ListUsers(w http.ResponseWriter, r *http.Request) {
	items, err := h.svc.ListUserOptions(r.Context(), r.URL.Query().Get("role"))
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}
