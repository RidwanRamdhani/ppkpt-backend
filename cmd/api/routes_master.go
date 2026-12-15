package main

import (
	"net/http"

	"github.com/RidwanRamdhani/ppkpt-backend/internal/auth"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/master"
)

// registerMasterRoutes memasang endpoint baca master regulasi (schema
// ppkpt_master). Read-only dan hanya untuk petugas terautentikasi.
//
// Pivot jenis dugaan laporan sudah dipindahkan ke ppkpt_master.violations
// (#2/#5, migrasi 0009). Tabel lama violation_types sengaja tidak dihapus.
func registerMasterRoutes(mux *http.ServeMux, deps Dependencies) {
	handler := master.NewHandler(master.NewService(deps.Pool))

	// Katalog publik untuk form pelaporan portal (R14): pelapor tidak punya
	// sesi. Didaftarkan sebelum guard auth agar tidak ikut hilang saat layanan
	// auth tidak tersedia.
	mux.Handle("GET /api/public/violations", http.HandlerFunc(handler.PublicViolations))

	if deps.Auth == nil {
		return
	}

	mux.Handle("GET /api/master/regulations",
		deps.Auth.Protect(auth.PermMasterView, http.HandlerFunc(handler.Regulations)))
	mux.Handle("GET /api/master/violations",
		deps.Auth.Protect(auth.PermMasterView, http.HandlerFunc(handler.Violations)))
	mux.Handle("GET /api/master/ethics-violations",
		deps.Auth.Protect(auth.PermMasterView, http.HandlerFunc(handler.EthicsViolations)))
	mux.Handle("GET /api/master/factors",
		deps.Auth.Protect(auth.PermMasterView, http.HandlerFunc(handler.Factors)))
	mux.Handle("GET /api/master/sanctions",
		deps.Auth.Protect(auth.PermMasterView, http.HandlerFunc(handler.Sanctions)))
	mux.Handle("GET /api/master/followups",
		deps.Auth.Protect(auth.PermMasterView, http.HandlerFunc(handler.Followups)))
}
