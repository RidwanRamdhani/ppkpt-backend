package main

import (
	"net/http"

	"github.com/RidwanRamdhani/ppkpt-backend/internal/auth"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/review"
)

// registerReviewRoutes memasang endpoint penelaahan dan pemeriksaan (M05).
// Semua route memakai sesi dan permission Satgas; pengecekan PJ dilakukan oleh
// layanan review.
func registerReviewRoutes(mux *http.ServeMux, deps Dependencies) {
	if deps.Auth == nil {
		return
	}

	// Tenggat kini per kasus (R9); Options review/workflow tidak lagi dipakai.
	svc := review.NewService(deps.Pool, deps.Evidence, deps.Audit, deps.Notifier, deps.Logger, review.Options{})
	handler := review.NewHandler(svc, deps.Logger, submitBodyLimit(deps.Config))

	mux.Handle("POST /api/cases/{id}/review",
		deps.Auth.Protect(auth.PermCaseReview, http.HandlerFunc(handler.SaveReview)))
	mux.Handle("POST /api/cases/{id}/review/continue",
		deps.Auth.Protect(auth.PermCaseReview, http.HandlerFunc(handler.ContinueReview)))
	mux.Handle("POST /api/cases/{id}/review/close",
		deps.Auth.Protect(auth.PermCaseReview, http.HandlerFunc(handler.CloseReview)))
	mux.Handle("POST /api/cases/{id}/sessions",
		deps.Auth.Protect(auth.PermCaseExamine, http.HandlerFunc(handler.CreateSession)))
	mux.Handle("POST /api/cases/{id}/evidences",
		deps.Auth.Protect(auth.PermCaseExamine, http.HandlerFunc(handler.UploadEvidence)))

	// Berita Acara Pengaduan dibuat sistem dari data kasus (menggantikan
	// unggah manual BAI di UI). Disimpan sebagai berkas BAI.
	minutes := review.NewMinutesHandler(svc, deps.Logger)
	mux.Handle("GET /api/cases/{id}/minutes/draft",
		deps.Auth.Protect(auth.PermCaseExamine, http.HandlerFunc(minutes.Draft)))
	mux.Handle("POST /api/cases/{id}/minutes/preview",
		deps.Auth.Protect(auth.PermCaseExamine, http.HandlerFunc(minutes.Preview)))
	mux.Handle("POST /api/cases/{id}/minutes",
		deps.Auth.Protect(auth.PermCaseExamine, http.HandlerFunc(minutes.Save)))
}
