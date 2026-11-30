package sales

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shetoader/backend/internal/identity"
	"github.com/shetoader/backend/internal/platform/config"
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

func seedBusiness(t *testing.T, pool *pgxpool.Pool) (identity.Principal, uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	bizID := uuid.New()
	userID := uuid.New()
	deviceID := uuid.New()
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
	return identity.Principal{UserID: userID, BusinessID: bizID, DeviceID: deviceID, Role: "owner"}, cashID
}

func TestSaleCreateReplayAndAtomic(t *testing.T) {
	pool := testPool(t)
	svc := NewServiceWithConfig(pool, 7)
	p, cashID := seedBusiness(t, pool)
	ctx := context.Background()
	id := uuid.New()
	now := time.Now().UTC()
	req := CreateSaleRequest{ID: &id, OccurredAt: &now, TotalSantim: 1000, Payments: []PaymentRequest{{Method: "cash", MoneyAccountID: &cashID, AmountSantim: 1000}}}
	res1, err := svc.CreateSale(ctx, p, req)
	if err != nil {
		t.Fatal(err)
	}
	if res1.Replay {
		t.Fatal("expected first create not replay")
	}
	res2, err := svc.CreateSale(ctx, p, req)
	if err != nil {
		t.Fatal(err)
	}
	if !res2.Replay {
		t.Fatal("expected replay")
	}
	var salesCount, movCount, payCount, sumCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM sales`).Scan(&salesCount); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM money_movements`).Scan(&movCount); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM sale_payments`).Scan(&payCount); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM daily_summaries`).Scan(&sumCount); err != nil {
		t.Fatal(err)
	}
	if salesCount != 1 || movCount != 1 || payCount != 1 || sumCount != 1 {
		t.Fatalf("unexpected counts %d %d %d %d", salesCount, movCount, payCount, sumCount)
	}
	req2 := CreateSaleRequest{ID: &id, OccurredAt: &now, TotalSantim: 1200, Payments: []PaymentRequest{{Method: "cash", MoneyAccountID: &cashID, AmountSantim: 1200}}}
	_, err = svc.CreateSale(ctx, p, req2)
	if err == nil {
		t.Fatal("expected mismatch")
	}
}

func TestVoidReversalOnly(t *testing.T) {
	pool := testPool(t)
	svc := NewServiceWithConfig(pool, 7)
	p, cashID := seedBusiness(t, pool)
	ctx := context.Background()
	id := uuid.New()
	_, err := svc.CreateSale(ctx, p, CreateSaleRequest{ID: &id, TotalSantim: 500, Payments: []PaymentRequest{{Method: "cash", MoneyAccountID: &cashID, AmountSantim: 500}}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.VoidSale(ctx, p, id, VoidSaleRequest{Reason: "mistake"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.VoidSale(ctx, p, id, VoidSaleRequest{Reason: "mistake"})
	if err != nil {
		t.Fatal(err)
	}
	var saleCount, movCount int
	var outSum int64
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM sales`).Scan(&saleCount); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM money_movements`).Scan(&movCount); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT COALESCE(sum(out_santim),0) FROM daily_summaries WHERE source_type='sale_void'`).Scan(&outSum); err != nil {
		t.Fatal(err)
	}
	if saleCount != 1 || movCount != 2 || outSum != 500 {
		t.Fatalf("unexpected %d %d %d", saleCount, movCount, outSum)
	}
	var voidSourceCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM money_movements WHERE source_type='sale'`).Scan(&voidSourceCount); err != nil {
		t.Fatal(err)
	}
	if voidSourceCount != 1 {
		t.Fatalf("original sale movement mutated? %d", voidSourceCount)
	}
}

func TestLateEntryRejected(t *testing.T) {
	pool := testPool(t)
	svc := NewServiceWithConfig(pool, 2)
	p, cashID := seedBusiness(t, pool)
	ctx := context.Background()
	old := time.Now().AddDate(0, 0, -10)
	id := uuid.New()
	_, err := svc.CreateSale(ctx, p, CreateSaleRequest{ID: &id, OccurredAt: &old, LateEntry: true, TotalSantim: 100, Payments: []PaymentRequest{{Method: "cash", MoneyAccountID: &cashID, AmountSantim: 100}}})
	if err == nil {
		t.Fatal("expected late entry rejection")
	}
}

func TestSaleReplayWithoutOccurredAt(t *testing.T) {
	pool := testPool(t)
	svc := NewServiceWithConfig(pool, 7)
	p, cashID := seedBusiness(t, pool)
	ctx := context.Background()
	id := uuid.New()
	req := CreateSaleRequest{ID: &id, TotalSantim: 700, Payments: []PaymentRequest{{Method: "cash", MoneyAccountID: &cashID, AmountSantim: 700}}}
	first, err := svc.CreateSale(ctx, p, req)
	if err != nil {
		t.Fatal(err)
	}
	if first.Replay {
		t.Fatal("expected first create not replay")
	}
	second, err := svc.CreateSale(ctx, p, req)
	if err != nil {
		t.Fatal(err)
	}
	if !second.Replay {
		t.Fatal("expected replay")
	}
}

func TestConcurrentSaleReplay(t *testing.T) {
	pool := testPool(t)
	svc := NewServiceWithConfig(pool, 7)
	p, cashID := seedBusiness(t, pool)
	ctx := context.Background()
	id := uuid.New()
	req := CreateSaleRequest{ID: &id, TotalSantim: 900, Payments: []PaymentRequest{{Method: "cash", MoneyAccountID: &cashID, AmountSantim: 900}}}
	const n = 8
	results := make([]CreateSaleResult, n)
	errs := make([]error, n)
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			results[i], errs[i] = svc.CreateSale(ctx, p, req)
		}(i)
	}
	close(start)
	wg.Wait()

	created := 0
	for i, err := range errs {
		if err != nil {
			t.Fatalf("request %d: %v", i, err)
		}
		if !results[i].Replay {
			created++
		}
	}
	if created != 1 {
		t.Fatalf("expected one create and %d replays, got %d creates", n-1, created)
	}
	var salesCount, movCount, payCount, sumCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM sales`).Scan(&salesCount); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM money_movements`).Scan(&movCount); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM sale_payments`).Scan(&payCount); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM daily_summaries`).Scan(&sumCount); err != nil {
		t.Fatal(err)
	}
	if salesCount != 1 || movCount != 1 || payCount != 1 || sumCount != 1 {
		t.Fatalf("unexpected counts %d %d %d %d", salesCount, movCount, payCount, sumCount)
	}
}
