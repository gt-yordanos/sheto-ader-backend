package customers

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shetoader/backend/internal/platform/config"
)

func TestCustomerCRUDTenantScoped(t *testing.T) {
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(context.Background(), cfg.DatabaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	ctx := context.Background()
	_, err = pool.Exec(ctx, `TRUNCATE money_movements, daily_summaries, sale_payments, sales, day_closings, customers, money_accounts, change_log, audit_log, memberships, business_settings, businesses, users RESTART IDENTITY CASCADE`)
	if err != nil {
		t.Fatal(err)
	}
	b1 := uuid.New()
	b2 := uuid.New()
	_, _ = pool.Exec(ctx, `INSERT INTO businesses(id,name,type) VALUES ($1,'A','shop'),($2,'B','shop')`, b1, b2)
	svc := NewService(pool)
	c, err := svc.Create(ctx, b1, customerRequest{Name: "Abel"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Get(ctx, b2, c.ID); err == nil {
		t.Fatal("expected not found across tenant")
	}
	items, err := svc.List(ctx, b1)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("expected 1 got %d", len(items))
	}
}
