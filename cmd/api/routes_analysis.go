package main

import (
	"net/http"

	"github.com/RidwanRamdhani/ppkpt-backend/internal/analysis"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/auth"
)

// registerAnalysisRoutes memasang endpoint analisis per terlapor (Diagram).
// Permission memakai case.examine (Satgas); status PJ diperiksa di service.
func registerAnalysisRoutes(mux *http.ServeMux, deps Dependencies) {
	if deps.Auth == nil {
		return
	}

	svc := analysis.NewService(deps.Pool, deps.Audit, deps.Logger)
	handler := analysis.NewHandler(svc, deps.Logger)

	mux.Handle("GET /api/cases/{id}/analyses",
		deps.Auth.Protect(auth.PermCaseExamine, http.HandlerFunc(handler.List)))
	mux.Handle("PUT /api/cases/{id}/analyses",
		deps.Auth.Protect(auth.PermCaseExamine, http.HandlerFunc(handler.Save)))
}
