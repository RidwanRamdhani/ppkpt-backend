package audit_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/RidwanRamdhani/ppkpt-backend/internal/audit"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestIntegrasiAuditReader(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL tidak diisi; tes integrasi dilewati")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("koneksi: %v", err)
	}
	defer pool.Close()

	writer := audit.NewService()
	for i := 0; i < 2; i++ {
		if err := writer.Log(ctx, pool, audit.Event{
			ActorType: audit.ActorSystem,
			Action:    audit.ActionAuditViewed,
			Entity:    "audit_log",
			IP:        "203.0.113.77",
		}); err != nil {
			t.Fatalf("tulis audit: %v", err)
		}
	}

	reader := audit.NewReader(pool)
	page, err := reader.List(ctx, audit.Filter{
		Action: audit.ActionAuditViewed, Entity: "audit_log", Page: 1, PageSize: 1,
	})
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if page.Total < 2 {
		t.Errorf("total = %d, ingin minimal 2", page.Total)
	}
	if len(page.Items) != 1 {
		t.Fatalf("items = %d, ingin 1 (page_size=1)", len(page.Items))
	}
	if page.Items[0].Action != audit.ActionAuditViewed {
		t.Errorf("action = %q", page.Items[0].Action)
	}

	page2, err := reader.List(ctx, audit.Filter{
		Action: audit.ActionAuditViewed, Entity: "audit_log", Page: 2, PageSize: 1,
	})
	if err != nil {
		t.Fatalf("List halaman 2: %v", err)
	}
	if len(page2.Items) != 1 {
		t.Fatalf("items halaman 2 = %d, ingin 1", len(page2.Items))
	}
	if page2.Items[0].ID >= page.Items[0].ID {
		t.Errorf("urutan harus terbaru lebih dulu: %d lalu %d", page.Items[0].ID, page2.Items[0].ID)
	}
}
