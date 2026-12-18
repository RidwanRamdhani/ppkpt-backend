package dashboard_test

// Uji performa dashboard (NFR-04) bersifat opt-in karena membutuhkan database
// berisi data uji besar. Contoh:
//
//	TEST_DATABASE_URL=... TEST_DASHBOARD_PERF=1 go test ./internal/dashboard -run TestPerformance -v
//
// Isi database lebih dulu dengan `go run ./cmd/seed -cases 10000` pada database
// uji (bukan produksi). Batas 5 detik per permintaan mengikuti NFR-04.

import (
	"context"
	"io"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/RidwanRamdhani/ppkpt-backend/internal/auth"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/dashboard"
	"github.com/RidwanRamdhani/ppkpt-backend/internal/deadline"
	"github.com/jackc/pgx/v5/pgxpool"
)

const performanceBudget = 5 * time.Second

func TestPerformanceDashboard(t *testing.T) {
	if os.Getenv("TEST_DASHBOARD_PERF") != "1" {
		t.Skip("set TEST_DASHBOARD_PERF=1 dan TEST_DATABASE_URL untuk uji performa")
	}
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL tidak diisi")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("koneksi: %v", err)
	}
	t.Cleanup(pool.Close)
	if err := pool.Ping(ctx); err != nil {
		t.Fatalf("ping: %v", err)
	}

	svc := dashboard.NewService(pool,
		slog.New(slog.NewTextHandler(io.Discard, nil)),
		dashboard.Options{WarnReviewDays: 2, WarnExamDays: 7})
	actor := dashboard.Actor{UserID: 1, Role: auth.RoleSatgas}

	now := time.Now().In(deadline.Jakarta)
	filter := dashboard.Filter{
		Kind: dashboard.PeriodYear,
		Year: now.Year(),
		From: now.AddDate(0, 0, -365),
		To:   now,
	}

	measure := func(name string, call func() error) {
		t.Helper()
		start := time.Now()
		if err := call(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		elapsed := time.Since(start)
		t.Logf("%s: %v", name, elapsed.Round(time.Millisecond))
		if elapsed > performanceBudget {
			t.Errorf("%s melebihi %v: %v", name, performanceBudget, elapsed)
		}
	}

	measure("summary", func() error {
		_, err := svc.Summary(ctx, actor, filter)
		return err
	})
	measure("distribution", func() error {
		_, err := svc.Distribution(ctx, actor, filter)
		return err
	})
	measure("workload", func() error {
		_, err := svc.Workload(ctx, actor)
		return err
	})
}
