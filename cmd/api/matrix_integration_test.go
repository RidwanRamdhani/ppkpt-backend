package main

// Tes matriks hak akses (NFR-10, SDD Lampiran "Matriks Hak Akses"): setiap
// endpoint petugas diuji terhadap {tanpa sesi, SATGAS, PEJABAT}. Ini melengkapi
// TestPermissionMatrix (yang menguji peta permission) dengan membuktikan bahwa
// route benar-benar terpasang dengan permission yang tepat.
//
// Butuh PostgreSQL dengan migrasi terpasang (role aplikasi ppkpt_app):
//
//	TEST_DATABASE_URL=postgres://ppkpt_app:secret@localhost:5432/ppkpt?sslmode=disable go test ./cmd/api
//
// Akun uji tidak dihapus karena audit_logs bersifat append-only dan menunjuk
// users (konvensi yang sama dengan tes integrasi modul lain).

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/RidwanRamdhani/ppkpt-backend/internal/audit"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/auth"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/config"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/evidence"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/notification"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/platform/storage"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"
)

const matrixPassword = "Sandi-Matriks-123" //nolint:gosec // kredensial uji, bukan rahasia

// matrixStore adalah object storage palsu; tes matriks tidak mengunggah berkas.
type matrixStore struct{}

func (matrixStore) Put(context.Context, string, io.Reader, int64, string) error { return nil }
func (matrixStore) Get(context.Context, string) (*storage.Object, error) {
	return nil, errors.New("objek tidak tersedia pada tes matriks")
}
func (matrixStore) Remove(context.Context, string) error { return nil }

// matrixSender menelan email agar worker notifikasi tidak menyentuh jaringan.
type matrixSender struct{}

func (matrixSender) Send(string, string, string) {}

// matrixRoute adalah satu endpoint petugas beserta permission yang seharusnya
// dipasang. Path memakai id yang tidak ada agar handler berhenti di 404 setelah
// otorisasi lolos (bukan 403 milik bisnis).
type matrixRoute struct {
	method string
	path   string
	perm   auth.Permission
}

func matrixRoutes() []matrixRoute {
	return []matrixRoute{
		{http.MethodGet, "/api/cases?assigned=none", auth.PermCaseList},
		{http.MethodPost, "/api/cases", auth.PermManualReportCreate},
		{http.MethodGet, "/api/cases/999999999", auth.PermCaseView},
		{http.MethodGet, "/api/cases/999999999/history", auth.PermCaseView},
		{http.MethodPost, "/api/cases/999999999/assign", auth.PermCaseAssign},
		{http.MethodGet, "/api/cases/999999999/assignments", auth.PermCaseAssign},
		{http.MethodPost, "/api/cases/999999999/assignment-letter/preview", auth.PermCaseAssign},
		{http.MethodGet, "/api/cases/999999999/assignment-letter", auth.PermAssignmentLetterView},
		{http.MethodGet, "/api/cases/999999999/assignment-letter/pdf", auth.PermAssignmentLetterView},
		{http.MethodGet, "/api/admin/assignment-letter-defaults", auth.PermCaseAssign},
		{http.MethodPost, "/api/cases/999999999/assignment-letter/signed", auth.PermCaseAssign},
		{http.MethodGet, "/api/admin/assignment-letters/pending", auth.PermCaseAssign},
		{http.MethodGet, "/api/cases/999999999/minutes/draft", auth.PermCaseExamine},
		{http.MethodPost, "/api/cases/999999999/minutes/preview", auth.PermCaseExamine},
		{http.MethodPost, "/api/cases/999999999/minutes", auth.PermCaseExamine},
		{http.MethodPost, "/api/cases/999999999/verification", auth.PermCaseVerify},
		{http.MethodPost, "/api/cases/999999999/parties", auth.PermPartyWrite},
		{http.MethodPut, "/api/cases/999999999/parties/1", auth.PermPartyWrite},
		{http.MethodPost, "/api/cases/999999999/review", auth.PermCaseReview},
		{http.MethodPost, "/api/cases/999999999/review/continue", auth.PermCaseReview},
		{http.MethodPost, "/api/cases/999999999/review/close", auth.PermCaseReview},
		{http.MethodPost, "/api/cases/999999999/sessions", auth.PermCaseExamine},
		{http.MethodPost, "/api/cases/999999999/evidences", auth.PermCaseExamine},
		{http.MethodPut, "/api/cases/999999999/condition", auth.PermCaseCondition},
		{http.MethodPost, "/api/cases/999999999/referrals", auth.PermCaseReferral},
		{http.MethodPut, "/api/cases/999999999/referrals/1", auth.PermCaseReferral},
		{http.MethodGet, "/api/cases/999999999/analyses", auth.PermCaseExamine},
		{http.MethodPut, "/api/cases/999999999/analyses", auth.PermCaseExamine},
		{http.MethodPost, "/api/cases/999999999/conclusion", auth.PermConclusionWrite},
		{http.MethodPost, "/api/cases/999999999/conclusion/submit", auth.PermConclusionSubmit},
		{http.MethodGet, "/api/cases/999999999/decision-view", auth.PermDecisionView},
		{http.MethodPost, "/api/cases/999999999/decision", auth.PermDecisionRecord},
		{http.MethodPost, "/api/cases/999999999/delivery", auth.PermDeliveryRecord},
		{http.MethodPost, "/api/cases/999999999/close", auth.PermCaseClose},
		{http.MethodGet, "/api/evidences/999999999/download", auth.PermEvidenceDownload},
		{http.MethodGet, "/api/dashboard/summary", auth.PermDashboardView},
		{http.MethodGet, "/api/dashboard/distribution", auth.PermDashboardView},
		{http.MethodGet, "/api/dashboard/workload", auth.PermDashboardWorkload},
		{http.MethodGet, "/api/admin/audit-logs", auth.PermAuditView},
		{http.MethodGet, "/api/admin/audit-logs/actions", auth.PermAuditView},
		{http.MethodGet, "/api/admin/users", auth.PermUserList},
		{http.MethodGet, "/api/master/regulations", auth.PermMasterView},
		{http.MethodGet, "/api/master/violations", auth.PermMasterView},
		{http.MethodGet, "/api/master/ethics-violations", auth.PermMasterView},
		{http.MethodGet, "/api/master/factors", auth.PermMasterView},
		{http.MethodGet, "/api/master/sanctions", auth.PermMasterView},
		{http.MethodGet, "/api/master/followups", auth.PermMasterView},
	}
}

// matrixSubject adalah satu identitas pemanggil: token sesi kosong berarti
// tanpa login, selain itu token dipasang sebagai cookie ppkpt_session.
type matrixSubject struct {
	name  string
	token string
}

func TestIntegrasiMatriksHakAkses(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL tidak diisi; tes integrasi dilewati")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("koneksi: %v", err)
	}
	t.Cleanup(pool.Close)
	if err := pool.Ping(ctx); err != nil {
		t.Fatalf("ping: %v", err)
	}

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	auditor := audit.NewService()
	authSvc, err := auth.NewService(pool, auditor, logger, auth.Options{
		BcryptCost:        bcrypt.MinCost,
		LoginMaxAttempts:  5,
		LoginLockDuration: 15 * time.Minute,
		SessionIdle:       30 * time.Minute,
		SessionAbsolute:   8 * time.Hour,
		// MFAEnabled sengaja false: tes ini menguji otorisasi role, bukan alur
		// 2FA (lihat internal/auth/mfa_integration_test.go).
	})
	if err != nil {
		t.Fatalf("layanan auth: %v", err)
	}

	cfg := config.Config{
		AppEnv:             "test",
		AppOrigin:          testOrigin,
		BcryptCost:         bcrypt.MinCost,
		MaxUploadBytes:     1 << 20,
		MaxFilesPerRequest: 5,
		PinMaxAttempts:     5,
		PinLockMinutes:     15,
		Deadline: config.Deadline{
			ReviewDays: 7, ExamDays: 30, WarnReviewDays: 2, WarnExamDays: 7,
		},
	}
	router := NewRouter(Dependencies{
		Config:   cfg,
		Pool:     pool,
		Logger:   logger,
		Audit:    auditor,
		Auth:     authSvc,
		Evidence: evidence.NewService(matrixStore{}, auditor, logger, evidence.Options{}),
		Notifier: notification.New(matrixSender{}, logger),
	})

	satgasID, satgasToken := matrixLoginAs(t, ctx, authSvc, auth.RoleSatgas)
	pejabatID, pejabatToken := matrixLoginAs(t, ctx, authSvc, auth.RolePejabat)
	_, adminToken := matrixLoginAs(t, ctx, authSvc, auth.RoleAdmin)

	subjects := []matrixSubject{
		{name: "tanpa sesi"},
		{name: auth.RoleSatgas, token: satgasToken},
		{name: auth.RolePejabat, token: pejabatToken},
		{name: auth.RoleAdmin, token: adminToken},
	}

	for _, route := range matrixRoutes() {
		for _, subj := range subjects {
			rec := matrixSend(router, route.method, route.path, subj.token)

			switch {
			case subj.token == "":
				if rec.Code != http.StatusUnauthorized {
					t.Errorf("%s %s [%s]: %d, ingin 401 (NFR-10)",
						route.method, route.path, subj.name, rec.Code)
				}
			case !auth.Allowed(subj.name, route.perm):
				if rec.Code != http.StatusForbidden {
					t.Errorf("%s %s [%s]: %d (%s), ingin 403 untuk permission %s",
						route.method, route.path, subj.name, rec.Code, rec.Body.String(), route.perm)
				}
			default:
				// Role berhak: handler boleh menolak karena data tidak ada (404),
				// validasi (400/415/422), atau konflik (409), tetapi tidak boleh
				// 401 (sesi diabaikan), 403 (permission salah pasang), atau 405
				// (route/method tidak terdaftar).
				if rec.Code == http.StatusUnauthorized || rec.Code == http.StatusForbidden || rec.Code == http.StatusMethodNotAllowed {
					t.Errorf("%s %s [%s]: %d (%s), role seharusnya diizinkan",
						route.method, route.path, subj.name, rec.Code, rec.Body.String())
				}
			}
		}
	}

	// Penolakan role harus tercatat di audit (minimal satu per role yang ditolak).
	var denied int
	if err := pool.QueryRow(ctx, `
		SELECT count(*) FROM audit_logs
		WHERE action = $1 AND user_id = ANY($2)`,
		audit.ActionForbiddenAccess, []int64{satgasID, pejabatID}).Scan(&denied); err != nil {
		t.Fatalf("hitung audit penolakan: %v", err)
	}
	if denied < 2 {
		t.Errorf("audit FORBIDDEN_ACCESS = %d, ingin minimal 2 (satu per role)", denied)
	}

	// Katalog jenis dugaan untuk form portal (R14): harus 200 tanpa sesi dan
	// memuat 6 jenis master beserta landasan hukumnya.
	publicRec := matrixSend(router, http.MethodGet, "/api/public/violations", "")
	if publicRec.Code != http.StatusOK {
		t.Fatalf("GET /api/public/violations tanpa sesi: %d (%s), ingin 200",
			publicRec.Code, publicRec.Body.String())
	}
	if !strings.Contains(publicRec.Body.String(), `"legal_basis"`) ||
		!strings.Contains(publicRec.Body.String(), `"FISIK"`) {
		t.Errorf("katalog publik tidak memuat landasan hukum/jenis master: %s", publicRec.Body.String())
	}
}

// matrixLoginAs membuat akun dengan role tertentu lalu login (tanpa 2FA) untuk
// memperoleh token sesi nyata. Akun memakai awalan "matriks_" agar mudah
// dibedakan dari data lain.
func matrixLoginAs(t *testing.T, ctx context.Context, svc *auth.Service, role string) (int64, string) {
	t.Helper()
	username := fmt.Sprintf("matriks_%s_%d", strings.ToLower(role), time.Now().UnixNano())
	user, err := svc.CreateUser(ctx, auth.CreateUserInput{
		Name:               "Pengguna Uji Matriks",
		Username:           username,
		Email:              username + "@test.local",
		Role:               role,
		Password:           matrixPassword,
		MustChangePassword: false,
		Source:             "test",
	})
	if err != nil {
		t.Fatalf("CreateUser %s: %v", role, err)
	}

	res, err := svc.Login(ctx, auth.LoginInput{
		Identifier: username,
		Password:   matrixPassword,
		IP:         "203.0.113.10",
		UserAgent:  "go-test-matriks",
	})
	if err != nil {
		t.Fatalf("Login %s: %v", role, err)
	}
	if res.Token == "" {
		t.Fatalf("Login %s tidak menghasilkan token sesi (MFA tak diharapkan aktif)", role)
	}
	return user.ID, res.Token
}

// matrixSend menjalankan satu request dengan cookie sesi opsional. Origin
// sengaja tidak dikirim agar middleware CSRF tidak menghalangi (klien non-browser).
func matrixSend(h http.Handler, method, path, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(""))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: token})
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}
