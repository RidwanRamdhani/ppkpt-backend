package main

import (
	"net/http"

	"github.com/RidwanRamdhani/ppkpt-backend/internal/auth"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/master"
)

// registerMasterRoutes memasang endpoint baca master regulasi (schema
// ppkpt_master). Read-only dan hanya untuk petugas terautentikasi.
//
// TODO(Fase 2): pindahkan pivot jenis dugaan laporan ke ppkpt_master.violations
// (#2/#5). Tabel lama violation_types sengaja tidak dihapus.
func registerMasterRoutes(mux *http.ServeMux, deps Dependencies) {
	if deps.Auth == nil {
		return
	}

	handler := master.NewHandler(master.NewService(deps.Pool))

	mux.Handle("GET /api/master/regulations",
		deps.Auth.Protect(auth.PermMasterView, http.HandlerFunc(handler.Regulations)))
	mux.Handle("GET /api/master/violations",
		deps.Auth.Protect(auth.PermMasterView, http.HandlerFunc(handler.Violations)))
	mux.Handle("GET /api/master/factors",
		deps.Auth.Protect(auth.PermMasterView, http.HandlerFunc(handler.Factors)))
	mux.Handle("GET /api/master/sanctions",
		deps.Auth.Protect(auth.PermMasterView, http.HandlerFunc(handler.Sanctions)))
	mux.Handle("GET /api/master/followups",
		deps.Auth.Protect(auth.PermMasterView, http.HandlerFunc(handler.Followups)))
}
