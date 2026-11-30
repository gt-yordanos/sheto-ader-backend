package subscription

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shetoader/backend/internal/identity"
	"github.com/shetoader/backend/internal/platform/apierror"
	"github.com/shetoader/backend/internal/platform/config"
	"github.com/shetoader/backend/internal/platform/entitlement"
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
	if err := pool.Ping(context.Background()); err != nil {
		t.Fatal(err)
	}
	return pool
}

func randomDigits(t *testing.T) string {
	t.Helper()
	value, err := rand.Int(rand.Reader, big.NewInt(100000000))
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("%08d", value.Int64())
}

func newTestUUID(t *testing.T) uuid.UUID {
	t.Helper()
	id, err := uuid.NewV7()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func seedBusiness(t *testing.T, pool *pgxpool.Pool) identity.Principal {
	t.Helper()
	ctx := context.Background()
	businessID := newTestUUID(t)
	userID := newTestUUID(t)
	phone := "+2519" + randomDigits(t)
	if _, err := pool.Exec(ctx, `INSERT INTO businesses (id, name, type) VALUES ($1, 'Subscription Test', 'shop')`, businessID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO users (id, phone, password_hash, name) VALUES ($1, $2, 'x', 'Subscription Test')`, userID, phone); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO memberships (business_id, user_id, role, status) VALUES ($1, $2, 'owner', 'active')`, businessID, userID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM memberships WHERE business_id = $1`, businessID)
		_, _ = pool.Exec(ctx, `DELETE FROM businesses WHERE id = $1`, businessID)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, userID)
	})
	return identity.Principal{UserID: userID, BusinessID: businessID, Role: "owner"}
}

func addMember(t *testing.T, pool *pgxpool.Pool, businessID uuid.UUID) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	userID := newTestUUID(t)
	phone := "+2517" + randomDigits(t)
	if _, err := pool.Exec(ctx, `INSERT INTO users (id, phone, password_hash, name) VALUES ($1, $2, 'x', 'Member')`, userID, phone); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO memberships (business_id, user_id, role, status) VALUES ($1, $2, 'cashier', 'active')`, businessID, userID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM memberships WHERE business_id = $1 AND user_id = $2`, businessID, userID)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, userID)
	})
	return userID
}

func seedPlan(t *testing.T, pool *pgxpool.Pool, maxUsers *int) string {
	t.Helper()
	code := "subtest-" + uuid.NewString()
	_, err := pool.Exec(context.Background(), `
INSERT INTO plans (code, name, max_users, sort, active)
VALUES ($1, 'Subscription Test', $2, 99, true)`, code, maxUsers)
	if err != nil {
		t.Fatal(err)
	}
	return code
}

func insertPrice(t *testing.T, pool *pgxpool.Pool, planCode string, months int, amount int64, effectiveFrom time.Time) {
	t.Helper()
	_, err := pool.Exec(context.Background(), `
INSERT INTO plan_prices (id, plan_code, months, amount_santim, effective_from, reason)
VALUES ($1, $2, $3, $4, $5, 'test')`, newTestUUID(t), planCode, months, amount, effectiveFrom)
	if err != nil {
		t.Fatal(err)
	}
}

func insertSubscription(t *testing.T, pool *pgxpool.Pool, businessID uuid.UUID, planCode string, endsAt time.Time) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	id := newTestUUID(t)
	_, err := pool.Exec(ctx, `
INSERT INTO subscriptions (id, business_id, plan_code, starts_at, ends_at, source)
VALUES ($1, $2, $3, $4, $5, 'admin_grant')`, id, businessID, planCode, endsAt.Add(-24*time.Hour), endsAt)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM subscriptions WHERE id = $1`, id)
	})
	return id
}

func cleanupOrders(t *testing.T, pool *pgxpool.Pool, orderIDs []uuid.UUID) {
	t.Helper()
	t.Cleanup(func() {
		ctx := context.Background()
		for _, id := range orderIDs {
			_, _ = pool.Exec(ctx, `DELETE FROM sub_payments WHERE order_id = $1`, id)
			_, _ = pool.Exec(ctx, `DELETE FROM subscriptions WHERE order_id = $1`, id)
			_, _ = pool.Exec(ctx, `DELETE FROM sub_orders WHERE id = $1`, id)
		}
	})
}

func seedVerification(t *testing.T, pool *pgxpool.Pool, principal identity.Principal, amount int64, receiverMatch string) uuid.UUID {
	t.Helper()
	ctx := context.Background()
	id := newTestUUID(t)
	clientID := newTestUUID(t)
	ref := "subref-" + uuid.NewString()
	provider := "testbank"
	_, err := pool.Exec(ctx, `
INSERT INTO verifications (id, business_id, user_id, client_id, context, source, provider, canonical_ref, outcome, receiver_match, amount_santim, checks)
VALUES ($1, $2, $3, $4, 'subscription', 'qr', $5, $6, 'verified', $7, $8, '{}'::jsonb)`,
		id, principal.BusinessID, principal.UserID, clientID, provider, ref, receiverMatch, amount)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM verifications WHERE id = $1`, id)
		_, _ = pool.Exec(ctx, `DELETE FROM receipt_claims WHERE provider = $1 AND ref_canonical = $2`, provider, ref)
	})
	return id
}

func TestSeedPrices(t *testing.T) {
	pool := testPool(t)
	expected := map[string]map[int]int64{
		"starter":   {1: 700, 3: 1800, 6: 3300, 12: 6000},
		"basic":     {1: 950, 3: 2400, 6: 4400, 12: 8000},
		"business":  {1: 1000, 3: 2700, 6: 5000, 12: 9000},
		"growth":    {1: 1200, 3: 3200, 6: 6000, 12: 11000},
		"unlimited": {1: 1500, 3: 4000, 6: 7500, 12: 14000},
	}
	for planCode, months := range expected {
		for month, birr := range months {
			var amount int64
			err := pool.QueryRow(context.Background(), `
SELECT amount_santim
FROM plan_prices
WHERE plan_code = $1 AND months = $2 AND effective_from <= now()
ORDER BY effective_from DESC, created_at DESC, id DESC
LIMIT 1`, planCode, month).Scan(&amount)
			if err != nil {
				t.Fatalf("%s %d month: %v", planCode, month, err)
			}
			if amount != birr*100 {
				t.Fatalf("%s %d month amount = %d, want %d", planCode, month, amount, birr*100)
			}
		}
	}
}

func TestEffectivePriceSelectionAndOrderAmount(t *testing.T) {
	pool := testPool(t)
	principal := seedBusiness(t, pool)
	planCode := seedPlan(t, pool, nil)
	insertPrice(t, pool, planCode, 1, 10000, time.Now().Add(-time.Hour))
	insertPrice(t, pool, planCode, 1, 99999, time.Now().Add(time.Hour))
	svc := NewService(pool)
	order, err := svc.CreateOrder(context.Background(), principal, CreateOrderRequest{PlanCode: planCode, Months: 1})
	if err != nil {
		t.Fatal(err)
	}
	cleanupOrders(t, pool, []uuid.UUID{order.ID})
	if order.AmountSantim != 10000 {
		t.Fatalf("order amount = %d, want 10000", order.AmountSantim)
	}
	if !order.ExpiresAt.After(time.Now()) {
		t.Fatalf("order expiry = %s, want future", order.ExpiresAt)
	}
	var stored int64
	if err := pool.QueryRow(context.Background(), `SELECT amount_santim FROM sub_orders WHERE id = $1`, order.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != 10000 {
		t.Fatalf("stored amount = %d, want 10000", stored)
	}
}

func TestPlanPricesAppendOnly(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	var id uuid.UUID
	if err := pool.QueryRow(ctx, `
SELECT id FROM plan_prices
WHERE plan_code = 'starter' AND months = 1 AND effective_from <= now()
ORDER BY effective_from DESC, created_at DESC, id DESC
LIMIT 1`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE plan_prices SET amount_santim = amount_santim + 1 WHERE id = $1`, id); err == nil {
		t.Fatal("expected update to be blocked")
	}
	if _, err := pool.Exec(ctx, `DELETE FROM plan_prices WHERE id = $1`, id); err == nil {
		t.Fatal("expected delete to be blocked")
	}
}

func TestAttachPaymentOneWinner(t *testing.T) {
	pool := testPool(t)
	principal := seedBusiness(t, pool)
	planCode := seedPlan(t, pool, nil)
	insertPrice(t, pool, planCode, 1, 70000, time.Now().Add(-time.Hour))
	svc := NewService(pool)
	order1, err := svc.CreateOrder(context.Background(), principal, CreateOrderRequest{PlanCode: planCode, Months: 1})
	if err != nil {
		t.Fatal(err)
	}
	order2, err := svc.CreateOrder(context.Background(), principal, CreateOrderRequest{PlanCode: planCode, Months: 1})
	if err != nil {
		t.Fatal(err)
	}
	orderIDs := []uuid.UUID{order1.ID, order2.ID}
	cleanupOrders(t, pool, orderIDs)
	verificationID := seedVerification(t, pool, principal, 70000, "strong")
	request := AttachPaymentRequest{VerificationID: verificationID}
	type attempt struct {
		result PaymentResult
		err    error
	}
	attempts := make([]attempt, 2)
	start := make(chan struct{})
	var wait sync.WaitGroup
	for i, orderID := range orderIDs {
		wait.Add(1)
		go func(index int, id uuid.UUID) {
			defer wait.Done()
			<-start
			attempts[index].result, attempts[index].err = svc.AttachPayment(context.Background(), principal, id, request)
		}(i, orderID)
	}
	close(start)
	wait.Wait()
	wins := 0
	duplicates := 0
	for _, item := range attempts {
		if item.err == nil {
			wins++
			continue
		}
		var apiErr *apierror.Error
		if errors.As(item.err, &apiErr) && apiErr.Code == "DUPLICATE_RECEIPT" {
			duplicates++
			continue
		}
		t.Fatalf("attach payment: %v", item.err)
	}
	if wins != 1 || duplicates != 1 {
		t.Fatalf("wins = %d, duplicates = %d, want 1 and 1", wins, duplicates)
	}
	paid := 0
	for _, id := range orderIDs {
		var state string
		if err := pool.QueryRow(context.Background(), `SELECT status FROM sub_orders WHERE id = $1`, id).Scan(&state); err != nil {
			t.Fatal(err)
		}
		if state == "paid" {
			paid++
		}
	}
	if paid != 1 {
		t.Fatalf("paid orders = %d, want 1", paid)
	}
	var subscriptions int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM subscriptions WHERE order_id IN ($1, $2)`, orderIDs[0], orderIDs[1]).Scan(&subscriptions); err != nil {
		t.Fatal(err)
	}
	var payments int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM sub_payments WHERE status = 'auto_approved' AND order_id IN ($1, $2)`, orderIDs[0], orderIDs[1]).Scan(&payments); err != nil {
		t.Fatal(err)
	}
	if subscriptions != 1 || payments != 1 {
		t.Fatalf("subscriptions = %d, payments = %d, want 1 and 1", subscriptions, payments)
	}
}

func TestDowngradeBlockedBySeats(t *testing.T) {
	pool := testPool(t)
	principal := seedBusiness(t, pool)
	ctx := context.Background()
	insertSubscription(t, pool, principal.BusinessID, "business", time.Now().AddDate(0, 1, 0))
	addMember(t, pool, principal.BusinessID)
	second := addMember(t, pool, principal.BusinessID)
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM subscriptions WHERE business_id = $1`, principal.BusinessID)
	})
	svc := NewService(pool)
	_, err := svc.Downgrade(ctx, principal.BusinessID, "basic")
	var apiErr *apierror.Error
	if !errors.As(err, &apiErr) || apiErr.Code != "DOWNGRADE_BLOCKED_SEATS" || apiErr.Status != http.StatusConflict {
		t.Fatalf("downgrade error = %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE memberships SET status = 'removed' WHERE business_id = $1 AND user_id = $2`, principal.BusinessID, second); err != nil {
		t.Fatal(err)
	}
	info, err := svc.Downgrade(ctx, principal.BusinessID, "basic")
	if err != nil {
		t.Fatal(err)
	}
	if info.PlanCode != "basic" || info.State != entitlement.StateActive || info.SeatsUsed != 2 {
		t.Fatalf("downgrade info = %+v", info)
	}
	if info.MaxUsers == nil || *info.MaxUsers != 2 {
		t.Fatalf("max users = %+v, want 2", info.MaxUsers)
	}
}

func TestEntitlementStates(t *testing.T) {
	pool := testPool(t)
	principal := seedBusiness(t, pool)
	now := time.Now().UTC()
	cases := []struct {
		name   string
		endsAt time.Time
		want   entitlement.State
	}{
		{name: "active", endsAt: now.Add(time.Hour), want: entitlement.StateActive},
		{name: "grace", endsAt: now.Add(-time.Hour), want: entitlement.StateGrace},
		{name: "read only", endsAt: now.AddDate(0, 0, -10), want: entitlement.StateReadOnly},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			ctx := context.Background()
			if _, err := pool.Exec(ctx, `DELETE FROM subscriptions WHERE business_id = $1`, principal.BusinessID); err != nil {
				t.Fatal(err)
			}
			insertSubscription(t, pool, principal.BusinessID, "basic", testCase.endsAt)
			info, err := entitlement.Get(ctx, pool, principal.BusinessID)
			if err != nil {
				t.Fatal(err)
			}
			if info.State != testCase.want {
				t.Fatalf("state = %s, want %s", info.State, testCase.want)
			}
			if info.PlanCode != "basic" || info.SeatsUsed != 1 {
				t.Fatalf("info = %+v", info)
			}
			if info.MaxUsers == nil || *info.MaxUsers != 2 {
				t.Fatalf("max users = %+v, want 2", info.MaxUsers)
			}
			if info.EndsAt == nil {
				t.Fatal("expected ends_at")
			}
		})
	}
}

func TestReminderUniqueness(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	businessIDs := make([]uuid.UUID, 0, 3)
	subscriptionIDs := make([]uuid.UUID, 0, 3)
	kinds := []string{"7d", "3d", "1d"}
	now := time.Now().UTC()
	for _, days := range []int{7, 3, 1} {
		principal := seedBusiness(t, pool)
		businessID := principal.BusinessID
		subscriptionID := insertSubscription(t, pool, businessID, "starter", now.AddDate(0, 0, days))
		businessIDs = append(businessIDs, businessID)
		subscriptionIDs = append(subscriptionIDs, subscriptionID)
		t.Cleanup(func() {
			for _, kind := range kinds {
				_, _ = pool.Exec(ctx, `DELETE FROM idempotency_keys WHERE scope_id = $1 AND key = $2`, businessID, subscriptionID.String()+":"+kind)
			}
		})
	}
	svc := NewService(pool)
	first, err := svc.GenerateReminders(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if first < 3 {
		t.Fatalf("generated %d reminders, want at least 3", first)
	}
	if _, err := svc.GenerateReminders(ctx); err != nil {
		t.Fatal(err)
	}
	for i, businessID := range businessIDs {
		for _, kind := range kinds {
			var count int
			err := pool.QueryRow(ctx, `
SELECT count(*) FROM idempotency_keys
WHERE scope_id = $1 AND key = $2 AND endpoint = 'subscription_reminder'`, businessID, subscriptionIDs[i].String()+":"+kind).Scan(&count)
			if err != nil {
				t.Fatal(err)
			}
			want := 0
			if kind == kinds[i] {
				want = 1
			}
			if count != want {
				t.Fatalf("business %d kind %s count = %d, want %d", i, kind, count, want)
			}
		}
	}
}
