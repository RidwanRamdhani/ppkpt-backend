package master_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/RidwanRamdhani/ppkpt-backend/internal/master"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/platform/httpx"
	"github.com/jackc/pgx/v5/pgxpool"
)

func newMasterService(t *testing.T) (*master.Service, context.Context, func()) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL tidak diisi; tes integrasi dilewati")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		cancel()
		t.Fatalf("koneksi: %v", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		cancel()
		t.Fatalf("ping: %v", err)
	}
	return master.NewService(pool), ctx, func() {
		pool.Close()
		cancel()
	}
}

func TestIntegrasiMasterSeed(t *testing.T) {
	svc, ctx, closeFn := newMasterService(t)
	defer closeFn()

	regulations, err := svc.Regulations(ctx)
	if err != nil {
		t.Fatalf("Regulations: %v", err)
	}
	if len(regulations) < 9 {
		t.Fatalf("regulasi = %d, ingin minimal 9", len(regulations))
	}
	var pm55Found bool
	for _, regulation := range regulations {
		if regulation.ID != "PM55" {
			continue
		}
		pm55Found = true
		if len(regulation.Versions) == 0 {
			t.Fatal("PM55 tidak memiliki versi")
		}
		if regulation.Versions[0].ReviewStatus != "PENDING_LEGAL_APPROVAL" {
			t.Errorf("review_status = %q, ingin PENDING_LEGAL_APPROVAL", regulation.Versions[0].ReviewStatus)
		}
	}
	if !pm55Found {
		t.Fatal("regulasi PM55 tidak ditemukan")
	}

	violations, err := svc.Violations(ctx)
	if err != nil {
		t.Fatalf("Violations: %v", err)
	}
	if len(violations) != 6 {
		t.Errorf("jenis kekerasan = %d, ingin 6", len(violations))
	}
	if violations[0].Clause.Locator == "" {
		t.Error("jenis kekerasan tidak menyertakan pasal")
	}
	if violations[0].RegulationTitle == "" || violations[0].VersionID == "" {
		t.Error("jenis kekerasan tidak menyertakan konteks regulasi (#1)")
	}

	public, err := svc.PublicViolations(ctx)
	if err != nil {
		t.Fatalf("PublicViolations: %v", err)
	}
	if len(public) != 6 {
		t.Errorf("katalog publik = %d, ingin 6", len(public))
	}
	if public[0].LegalBasis.Locator == "" || public[0].LegalBasis.ReviewStatus == "" {
		t.Errorf("landasan hukum publik tidak lengkap: %+v", public[0])
	}
	if public[0].Label == "" || public[0].Description == "" {
		t.Errorf("label/deskripsi publik kosong: %+v", public[0])
	}

	mitigating, err := svc.Factors(ctx, "MITIGATING")
	if err != nil || len(mitigating) == 0 {
		t.Fatalf("faktor meringankan = %d, %v", len(mitigating), err)
	}

	ppkpt, err := svc.Sanctions(ctx, "MAHASISWA", "PPKPT", "")
	if err != nil || len(ppkpt) == 0 {
		t.Fatalf("sanksi PPKPT = %d, %v", len(ppkpt), err)
	}
	etik, err := svc.Sanctions(ctx, "", "KODE_ETIK", "")
	if err != nil || len(etik) == 0 {
		t.Fatalf("sanksi KODE_ETIK = %d, %v", len(etik), err)
	}

	followups, err := svc.Followups(ctx, "TIDAK_TERBUKTI")
	if err != nil || len(followups) == 0 {
		t.Fatalf("tindak lanjut = %d, %v", len(followups), err)
	}

	_, err = svc.Sanctions(ctx, "", "CAMPUR", "")
	var appErr *httpx.AppError
	if !errors.As(err, &appErr) || appErr.Status != 422 {
		t.Fatalf("track tidak sah = %v, ingin 422", err)
	}
}
