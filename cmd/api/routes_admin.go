package main

import (
	"net/http"

	"github.com/RidwanRamdhani/ppkpt-backend/internal/audit"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/auth"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/platform/httpx"
)

// registerAdminRoutes memasang endpoint khusus role ADMIN: audit log (#9) dan
// daftar akun untuk penugasan (#8). Tenggat kini diatur per kasus lewat
// POST /api/cases/{id}/assign.
func registerAdminRoutes(mux *http.ServeMux, deps Dependencies) {
	if deps.Auth == nil {
		return
	}

	auditHandler := audit.NewHandler(audit.NewReader(deps.Pool))
	mux.Handle("GET /api/admin/audit-logs",
		deps.Auth.Protect(auth.PermAuditView, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			principal, ok := auth.PrincipalFrom(r.Context())
			if !ok {
				httpx.WriteError(w, httpx.ErrUnauthorized())
				return
			}
			auditHandler.List(w, r, principal.UserID)
		})))
	mux.Handle("GET /api/admin/audit-logs/actions",
		deps.Auth.Protect(auth.PermAuditView, http.HandlerFunc(auditHandler.Actions)))

	authHandler := auth.NewHandler(deps.Auth)
	mux.Handle("GET /api/admin/users",
		deps.Auth.Protect(auth.PermUserList, http.HandlerFunc(authHandler.ListUsers)))
}
