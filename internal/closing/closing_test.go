package closing

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shetoader/backend/internal/identity"
	"github.com/shetoader/backend/internal/money"
	"github.com/shetoader/backend/internal/platform/config"
	"github.com/shetoader/backend/internal/sales"
)

func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(context.Background(), cfg.DatabaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	_, err = pool.Exec(context.Background(), `TRUNCATE money_movements, daily_summaries, sale_payments, sales, day_closings, customers, money_accounts, change_log, audit_log, memberships, business_settings, businesses, users RESTART IDENTITY CASCADE`)
	if err != nil {
		t.Fatal(err)
	}
	return pool
}

func seed(t *testing.T, pool *pgxpool.Pool) (identity.Principal, uuid.UUID) {
	ctx := context.Background()
	bizID := uuid.New()
	userID := uuid.New()
	_, err := pool.Exec(ctx, `INSERT INTO businesses(id,name,type) VALUES ($1,'Biz','shop')`, bizID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `INSERT INTO users(id,phone,password_hash,name) VALUES ($1,$2,'x','User')`, userID, "+2519"+fmt.Sprintf("%08d", time.Now().UnixNano()%100000000))
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `INSERT INTO memberships(business_id,user_id,role,status) VALUES ($1,$2,'owner','active')`, bizID, userID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `INSERT INTO business_settings(business_id,day_cutoff) VALUES ($1,'00:00')`, bizID)
	if err != nil {
		t.Fatal(err)
	}
	cashID := uuid.New()
	_, err = pool.Exec(ctx, `INSERT INTO money_accounts(id,business_id,kind,label,active) VALUES ($1,$2,'cash','Cash',true)`, cashID, bizID)
	if err != nil {
		t.Fatal(err)
	}
	return identity.Principal{UserID: userID, BusinessID: bizID, DeviceID: uuid.New(), Role: "owner"}, cashID
}

func TestDayReportCloseReopen(t *testing.T) {
	pool := testPool(t)
	p, cashID := seed(t, pool)
	ctx := context.Background()
	salesSvc := sales.NewServiceWithConfig(pool, 7)
	id := uuid.New()
	_, err := salesSvc.CreateSale(ctx, p, sales.CreateSaleRequest{ID: &id, TotalSantim: 1000, Payments: []sales.PaymentRequest{{Method: "cash", MoneyAccountID: &cashID, AmountSantim: 1000}}})
	if err != nil {
		t.Fatal(err)
	}
	date, err := money.ParseDate(timeNowDate())
	if err != nil {
		t.Fatal(err)
	}
	closingSvc := NewService(pool)
	report, err := closingSvc.DayReport(ctx, p.BusinessID, date)
	if err != nil {
		t.Fatal(err)
	}
	if report.Expected.CashNetSantim != 1000 {
		t.Fatalf("expected 1000 got %d", report.Expected.CashNetSantim)
	}
	res, err := closingSvc.CloseDay(ctx, p, date, CloseRequest{CountedCashSantim: 900})
	if err != nil {
		t.Fatal(err)
	}
	if res.VarianceSantim != -100 {
		t.Fatalf("variance %d", res.VarianceSantim)
	}
	_, err = salesSvc.CreateSale(ctx, p, sales.CreateSaleRequest{TotalSantim: 100, Payments: []sales.PaymentRequest{{Method: "cash", MoneyAccountID: &cashID, AmountSantim: 100}}})
	if err == nil {
		t.Fatal("expected day closed")
	}
	err = closingSvc.ReopenDay(ctx, p, date, ReopenRequest{Reason: "audit"})
	if err != nil {
		t.Fatal(err)
	}
	var actionCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action IN ('day_close','day_reopen')`).Scan(&actionCount); err != nil {
		t.Fatal(err)
	}
	if actionCount < 2 {
		t.Fatalf("expected audit entries, got %d", actionCount)
	}
}

func timeNowDate() string { return time.Now().UTC().Format("2006-01-02") }
