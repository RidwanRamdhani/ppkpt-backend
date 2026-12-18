// Package analysis mengimplementasikan alur analisis per terlapor (Diagram
// rekomendasi Satgas) pada Fase 3 revisi. Analisis disimpan per pihak TERLAPOR,
// memakai master regulasi secara read-only, dan menjadi prasyarat kesimpulan.
package analysis

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/RidwanRamdhani/ppkpt-backend/internal/audit"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/platform/db"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/platform/httpx"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/workflow"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Actor adalah pemanggil endpoint analisis.
type Actor struct {
	UserID int64
	Role   string
}

// MemberRef adalah identitas petugas yang menyimpan analisis.
type MemberRef struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// Service melayani baca/tulis analisis per terlapor.
type Service struct {
	pool   *pgxpool.Pool
	audit  *audit.Service
	logger *slog.Logger
	now    func() time.Time
}

// NewService membuat layanan analysis. auditor dan logger boleh nil.
func NewService(pool *pgxpool.Pool, auditor *audit.Service, logger *slog.Logger) *Service {
	if auditor == nil {
		auditor = audit.NewService()
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Service{pool: pool, audit: auditor, logger: logger, now: time.Now}
}

type caseAccess struct {
	status     string
	assignedTo *int64
}

const caseAccessSQL = `
SELECT status, assigned_to
FROM reports
WHERE id = $1`

func (s *Service) loadCase(ctx context.Context, q db.DBTX, reportID int64) (caseAccess, error) {
	var info caseAccess
	err := q.QueryRow(ctx, caseAccessSQL, reportID).Scan(&info.status, &info.assignedTo)
	if errors.Is(err, pgx.ErrNoRows) {
		return caseAccess{}, httpx.ErrNotFound()
	}
	if err != nil {
		return caseAccess{}, fmt.Errorf("analysis: baca akses kasus: %w", err)
	}
	return info, nil
}

// isPJ melaporkan apakah pemanggil adalah Satgas penanggung jawab kasus.
func isPJ(info caseAccess, userID int64) bool {
	return info.assignedTo != nil && *info.assignedTo == userID
}

// requireWritableCase memastikan pemanggil Satgas PJ dan kasus masih pada tahap
// PEMERIKSAAN (analisis menjadi read-only setelah kesimpulan diajukan).
func (s *Service) requireWritableCase(ctx context.Context, q db.DBTX, reportID, userID int64) (caseAccess, error) {
	info, err := s.loadCase(ctx, q, reportID)
	if err != nil {
		return caseAccess{}, err
	}
	if err := workflow.EnsureWritable(workflow.Status(info.status)); err != nil {
		return caseAccess{}, err
	}
	if !isPJ(info, userID) {
		return caseAccess{}, httpx.ErrForbidden()
	}
	if info.status != string(workflow.Pemeriksaan) {
		return caseAccess{}, httpx.ErrConflict("Analisis hanya dapat disimpan saat status PEMERIKSAAN.")
	}
	return info, nil
}

// requireReadableCase memastikan pemanggil Satgas PJ kasus (termasuk setelah
// kasus selesai untuk keperluan membaca riwayat).
func (s *Service) requireReadableCase(ctx context.Context, q db.DBTX, reportID, userID int64) (caseAccess, error) {
	info, err := s.loadCase(ctx, q, reportID)
	if err != nil {
		return caseAccess{}, err
	}
	if !isPJ(info, userID) {
		return caseAccess{}, httpx.ErrForbidden()
	}
	return info, nil
}

func trimText(value string) string {
	return strings.TrimSpace(value)
}

func fieldValidation(field, message string) *httpx.AppError {
	appErr := httpx.ErrValidation(message)
	appErr.Fields = map[string]string{field: message}
	return appErr
}
