package credit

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

type creditFixture struct {
	principal  identity.Principal
	customerID uuid.UUID
	cashID     uuid.UUID
	bankID     uuid.UUID
}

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
	_, err = pool.Exec(context.Background(), `TRUNCATE receipt_claims, credit_entries, credits, verifications, money_movements, daily_summaries, sale_payments, sales, day_closings, customers, money_accounts, change_log, audit_log, memberships, business_settings, businesses, users, devices RESTART IDENTITY CASCADE`)
	if err != nil {
		t.Fatal(err)
	}
	return pool
}

func seedCreditFixture(t *testing.T, pool *pgxpool.Pool) creditFixture {
	t.Helper()
	ctx := context.Background()
	businessID := mustUUID(t)
	userID := mustUUID(t)
	deviceID := mustUUID(t)
	customerID := mustUUID(t)
	cashID := mustUUID(t)
	bankID := mustUUID(t)
	phone := "+2519" + fmt.Sprintf("%08d", time.Now().UnixNano()%100000000)
	if _, err := pool.Exec(ctx, `INSERT INTO businesses(id,name,type) VALUES ($1,'Credit Biz','shop')`, businessID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO users(id,phone,password_hash,name) VALUES ($1,$2,'x','Credit User')`, userID, phone); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO devices(id,user_id) VALUES ($1,$2)`, deviceID, userID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO memberships(business_id,user_id,role,status) VALUES ($1,$2,'owner','active')`, businessID, userID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO business_settings(business_id,day_cutoff) VALUES ($1,'00:00')`, businessID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO customers(id,business_id,name) VALUES ($1,$2,'Debtor')`, customerID, businessID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO money_accounts(id,business_id,kind,label,active) VALUES ($1,$2,'cash','Cash',true)`, cashID, businessID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO money_accounts(id,business_id,kind,label,active) VALUES ($1,$2,'bank','Bank',true)`, bankID, businessID); err != nil {
		t.Fatal(err)
	}
	return creditFixture{
		principal:  identity.Principal{UserID: userID, BusinessID: businessID, DeviceID: deviceID, Role: "owner"},
		customerID: customerID,
		cashID:     cashID,
		bankID:     bankID,
	}
}

func mustUUID(t *testing.T) uuid.UUID {
	t.Helper()
	id, err := uuid.NewV7()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func createCredit(t *testing.T, ctx context.Context, svc *Service, f creditFixture, principalSantim int64, dueOn *time.Time) Credit {
	t.Helper()
	id := mustUUID(t)
	req := CreateRequest{ID: &id, CustomerID: f.customerID, PrincipalSantim: principalSantim, IssuedOn: time.Now().UTC().Format("2006-01-02")}
	if dueOn != nil {
		req.DueOn = dueOn.UTC().Format("2006-01-02")
	}
	item, err := svc.Create(ctx, f.principal, req)
	if err != nil {
		t.Fatal(err)
	}
	return item
}

func payCash(t *testing.T, ctx context.Context, svc *Service, f creditFixture, creditID uuid.UUID, amountSantim int64) CreditEntry {
	t.Helper()
	id := mustUUID(t)
	entry, err := svc.Pay(ctx, f.principal, creditID, PayRequest{
		ID:             &id,
		Method:         "cash",
		MoneyAccountID: &f.cashID,
		AmountSantim:   amountSantim,
	})
	if err != nil {
		t.Fatal(err)
	}
	return entry
}

func queryInt64(t *testing.T, pool *pgxpool.Pool, query string, args ...any) int64 {
	t.Helper()
	var value int64
	if err := pool.QueryRow(context.Background(), query, args...).Scan(&value); err != nil {
		t.Fatal(err)
	}
	return value
}

func TestConcurrentPaymentsUpdateBalanceAfterLock(t *testing.T) {
	pool := testPool(t)
	svc := NewService(pool)
	f := seedCreditFixture(t, pool)
	ctx := context.Background()
	creditRecord := createCredit(t, ctx, svc, f, 10000, nil)

	const payments = 4
	var wg sync.WaitGroup
	errs := make(chan error, payments)
	for i := 0; i < payments; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			id, err := uuid.NewV7()
			if err != nil {
				errs <- err
				return
			}
			_, err = svc.Pay(ctx, f.principal, creditRecord.ID, PayRequest{
				ID:             &id,
				Method:         "cash",
				MoneyAccountID: &f.cashID,
				AmountSantim:   2500,
			})
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}

	var balance int64
	if err := pool.QueryRow(ctx, `SELECT balance_santim FROM credits WHERE id=$1`, creditRecord.ID).Scan(&balance); err != nil {
		t.Fatal(err)
	}
	if balance != 0 {
		t.Fatalf("balance after concurrent payments = %d", balance)
	}
	if got := queryInt64(t, pool, `SELECT count(*) FROM credit_entries WHERE credit_id=$1`, creditRecord.ID); got != payments+1 {
		t.Fatalf("entry count = %d", got)
	}
	if got := queryInt64(t, pool, `SELECT COALESCE(SUM(amount_santim),0) FROM money_movements WHERE source_type='credit_payment'`); got != 10000 {
		t.Fatalf("movement total = %d", got)
	}
	if got := queryInt64(t, pool, `SELECT COALESCE(SUM(in_santim),0) FROM daily_summaries WHERE source_type='credit_payment'`); got != 10000 {
		t.Fatalf("summary total = %d", got)
	}
	id := mustUUID(t)
	_, err := svc.Pay(ctx, f.principal, creditRecord.ID, PayRequest{ID: &id, Method: "cash", MoneyAccountID: &f.cashID, AmountSantim: 1})
	if err == nil {
		t.Fatal("expected overpayment rejection")
	}
}

func TestOverpaymentRejected(t *testing.T) {
	pool := testPool(t)
	svc := NewService(pool)
	f := seedCreditFixture(t, pool)
	ctx := context.Background()
	creditRecord := createCredit(t, ctx, svc, f, 1000, nil)
	id := mustUUID(t)
	_, err := svc.Pay(ctx, f.principal, creditRecord.ID, PayRequest{
		ID:             &id,
		Method:         "cash",
		MoneyAccountID: &f.cashID,
		AmountSantim:   1200,
	})
	if err == nil {
		t.Fatal("expected overpayment error")
	}
	var balance int64
	var status string
	if err := pool.QueryRow(ctx, `SELECT balance_santim, status FROM credits WHERE id=$1`, creditRecord.ID).Scan(&balance, &status); err != nil {
		t.Fatal(err)
	}
	if balance != 1000 || status != "open" {
		t.Fatalf("credit changed after rejection: %d %s", balance, status)
	}
	if got := queryInt64(t, pool, `SELECT count(*) FROM credit_entries WHERE credit_id=$1`, creditRecord.ID); got != 1 {
		t.Fatalf("entry count = %d", got)
	}
	if got := queryInt64(t, pool, `SELECT count(*) FROM money_movements`); got != 0 {
		t.Fatalf("movement count = %d", got)
	}
}

func TestVerifiedReceiptClaimedInSameTransaction(t *testing.T) {
	pool := testPool(t)
	svc := NewService(pool)
	f := seedCreditFixture(t, pool)
	ctx := context.Background()
	creditRecord := createCredit(t, ctx, svc, f, 2000, nil)
	verificationID := mustUUID(t)
	if _, err := pool.Exec(ctx, `
		INSERT INTO verifications (
			id, business_id, user_id, device_id, client_id, context, source, provider, canonical_ref, outcome, amount_santim, total_paid_santim
		) VALUES ($1,$2,$3,$4,$5,'credit_payment','qr','telebirr','receipt-credit-1','verified',2500,2500)
	`, verificationID, f.principal.BusinessID, f.principal.UserID, f.principal.DeviceID, mustUUID(t)); err != nil {
		t.Fatal(err)
	}

	entryID := mustUUID(t)
	entry, err := svc.Pay(ctx, f.principal, creditRecord.ID, PayRequest{
		ID:             &entryID,
		Method:         "cash",
		MoneyAccountID: &f.cashID,
		AmountSantim:   1500,
		VerificationID: &verificationID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if entry.VerificationID == nil || *entry.VerificationID != verificationID {
		t.Fatal("verification_id was not stored on payment entry")
	}
	var claimRefID uuid.UUID
	var claimPurpose string
	if err := pool.QueryRow(ctx, `
		SELECT ref_id, purpose FROM receipt_claims WHERE provider='telebirr' AND ref_canonical='receipt-credit-1'
	`).Scan(&claimRefID, &claimPurpose); err != nil {
		t.Fatal(err)
	}
	if claimRefID != entryID || claimPurpose != "credit_payment" {
		t.Fatalf("unexpected claim %s %s", claimRefID, claimPurpose)
	}

	second := createCredit(t, ctx, svc, f, 2000, nil)
	duplicateID := mustUUID(t)
	_, err = svc.Pay(ctx, f.principal, second.ID, PayRequest{
		ID:             &duplicateID,
		Method:         "cash",
		MoneyAccountID: &f.cashID,
		AmountSantim:   500,
		VerificationID: &verificationID,
	})
	if err == nil {
		t.Fatal("expected duplicate receipt rejection")
	}
	if got := queryInt64(t, pool, `SELECT count(*) FROM credit_entries WHERE credit_id=$1`, second.ID); got != 1 {
		t.Fatalf("second credit entry count = %d", got)
	}
	if got := queryInt64(t, pool, `SELECT count(*) FROM receipt_claims`); got != 1 {
		t.Fatalf("claim count = %d", got)
	}
	if got := queryInt64(t, pool, `SELECT count(*) FROM money_movements`); got != 1 {
		t.Fatalf("movement count = %d", got)
	}
}

func TestReversalAppendsOnly(t *testing.T) {
	pool := testPool(t)
	svc := NewService(pool)
	f := seedCreditFixture(t, pool)
	ctx := context.Background()
	creditRecord := createCredit(t, ctx, svc, f, 1000, nil)
	payment := payCash(t, ctx, svc, f, creditRecord.ID, 600)

	reversalID := mustUUID(t)
	reversal, err := svc.Reverse(ctx, f.principal, creditRecord.ID, ReverseRequest{ID: &reversalID, EntryID: payment.ID})
	if err != nil {
		t.Fatal(err)
	}
	if reversal.Kind != "reversal" || reversal.ReversesEntryID == nil || *reversal.ReversesEntryID != payment.ID {
		t.Fatal("unexpected reversal entry")
	}
	if reversal.BalanceAfterSantim != 1000 {
		t.Fatalf("reversal balance_after = %d", reversal.BalanceAfterSantim)
	}
	var originalAmount int64
	var originalBalance int64
	var originalKind string
	if err := pool.QueryRow(ctx, `
		SELECT amount_santim, balance_after_santim, kind FROM credit_entries WHERE id=$1
	`, payment.ID).Scan(&originalAmount, &originalBalance, &originalKind); err != nil {
		t.Fatal(err)
	}
	if originalAmount != 600 || originalBalance != 400 || originalKind != "payment" {
		t.Fatalf("original entry mutated: %d %d %s", originalAmount, originalBalance, originalKind)
	}
	if got := queryInt64(t, pool, `SELECT COALESCE(SUM(out_santim),0) FROM daily_summaries WHERE source_type='credit_reversal'`); got != 600 {
		t.Fatalf("reversal summary out = %d", got)
	}
	if got := queryInt64(t, pool, `SELECT count(*) FROM money_movements WHERE source_type='credit_reversal' AND direction='out'`); got != 1 {
		t.Fatalf("reversal movement count = %d", got)
	}
	if _, err := pool.Exec(ctx, `UPDATE credit_entries SET amount_santim=1 WHERE id=$1`, payment.ID); err == nil {
		t.Fatal("expected append-only update rejection")
	}
	if _, err := pool.Exec(ctx, `DELETE FROM credit_entries WHERE id=$1`, payment.ID); err == nil {
		t.Fatal("expected append-only delete rejection")
	}
}

func TestStatementAndAgingMatchLedger(t *testing.T) {
	pool := testPool(t)
	svc := NewService(pool)
	f := seedCreditFixture(t, pool)
	ctx := context.Background()
	asOf := time.Now().UTC()
	dateAgo := func(days int) *time.Time {
		value := asOf.AddDate(0, 0, -days)
		return &value
	}
	first := createCredit(t, ctx, svc, f, 1000, dateAgo(3))
	second := createCredit(t, ctx, svc, f, 2000, dateAgo(10))
	third := createCredit(t, ctx, svc, f, 3000, dateAgo(40))
	payCash(t, ctx, svc, f, first.ID, 400)
	payCash(t, ctx, svc, f, second.ID, 500)
	thirdPayment := payCash(t, ctx, svc, f, third.ID, 1000)
	reversalID := mustUUID(t)
	if _, err := svc.Reverse(ctx, f.principal, third.ID, ReverseRequest{ID: &reversalID, EntryID: thirdPayment.ID, AmountSantim: int64Ptr(400)}); err != nil {
		t.Fatal(err)
	}

	statement, err := svc.Statement(ctx, f.principal.BusinessID, third.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(statement.Entries) != 3 {
		t.Fatalf("statement entry count = %d", len(statement.Entries))
	}
	for i := 1; i < len(statement.Entries); i++ {
		if statement.Entries[i].OccurredAt.Before(statement.Entries[i-1].OccurredAt) {
			t.Fatal("statement entries are not ordered by occurred_at")
		}
	}
	if statement.Entries[len(statement.Entries)-1].BalanceAfterSantim != 2400 {
		t.Fatalf("statement closing balance = %d", statement.Entries[len(statement.Entries)-1].BalanceAfterSantim)
	}

	report, err := svc.Aging(ctx, f.principal.BusinessID, asOf)
	if err != nil {
		t.Fatal(err)
	}
	dueByID := map[uuid.UUID]*time.Time{}
	rows, err := pool.Query(ctx, `SELECT id, due_on FROM credits WHERE business_id=$1`, f.principal.BusinessID)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id uuid.UUID
		var dueOn *time.Time
		if err := rows.Scan(&id, &dueOn); err != nil {
			t.Fatal(err)
		}
		dueByID[id] = dueOn
	}
	rows.Close()
	ledgerByID := map[uuid.UUID]int64{}
	rows, err = pool.Query(ctx, `
		SELECT credit_id, SUM(CASE kind WHEN 'issue' THEN amount_santim WHEN 'payment' THEN -amount_santim WHEN 'reversal' THEN amount_santim ELSE 0 END)
		FROM credit_entries WHERE business_id=$1 GROUP BY credit_id
	`, f.principal.BusinessID)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id uuid.UUID
		var balance int64
		if err := rows.Scan(&id, &balance); err != nil {
			t.Fatal(err)
		}
		ledgerByID[id] = balance
	}
	rows.Close()
	expected := map[string]int64{"0-7": 0, "8-30": 0, "30+": 0}
	for id, balance := range ledgerByID {
		if balance <= 0 {
			continue
		}
		days := 0
		if dueOn := dueByID[id]; dueOn != nil {
			days = int(asOf.Sub(*dueOn).Hours() / 24)
		}
		switch {
		case days <= 7:
			expected["0-7"] += balance
		case days <= 29:
			expected["8-30"] += balance
		default:
			expected["30+"] += balance
		}
	}
	var reportTotal int64
	for _, bucket := range report.Buckets {
		if bucket.BalanceSantim != expected[bucket.Bucket] {
			t.Fatalf("bucket %s = %d, want %d", bucket.Bucket, bucket.BalanceSantim, expected[bucket.Bucket])
		}
		reportTotal += bucket.BalanceSantim
	}
	if report.TotalBalanceSantim != reportTotal || reportTotal != 600+1500+2400 {
		t.Fatalf("aging total = %d", report.TotalBalanceSantim)
	}
}

func int64Ptr(value int64) *int64 {
	return &value
}
