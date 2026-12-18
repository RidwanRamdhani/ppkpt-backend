package main

import (
	"net/http"

	"github.com/RidwanRamdhani/ppkpt-backend/internal/auth"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/dashboard"
)

// registerDashboardRoutes memasang endpoint dashboard agregat (M08). Respons
// hanya berisi label dan angka (FR-45); daftar tindakan segera tetap diambil
// dari GET /api/cases?needs_action=true sesuai keputusan D8.
func registerDashboardRoutes(mux *http.ServeMux, deps Dependencies) {
	if deps.Auth == nil {
		return
	}

	handler := dashboard.NewHandler(
		dashboard.NewService(deps.Pool, deps.Logger, dashboard.Options{
			WarnReviewDays: deps.Config.Deadline.WarnReviewDays,
			WarnExamDays:   deps.Config.Deadline.WarnExamDays,
		}), deps.Logger)

	mux.Handle("GET /api/dashboard/summary",
		deps.Auth.Protect(auth.PermDashboardView, http.HandlerFunc(handler.Summary)))
	mux.Handle("GET /api/dashboard/distribution",
		deps.Auth.Protect(auth.PermDashboardView, http.HandlerFunc(handler.Distribution)))
	mux.Handle("GET /api/dashboard/workload",
		deps.Auth.Protect(auth.PermDashboardWorkload, http.HandlerFunc(handler.Workload)))
}
