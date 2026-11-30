package credit

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/shetoader/backend/internal/identity"
	"github.com/shetoader/backend/internal/platform/apierror"
)

func (s *Service) Create(ctx context.Context, principal identity.Principal, req CreateRequest) (Credit, error) {
	if req.PrincipalSantim <= 0 {
		return Credit{}, apierror.Validation("Principal must be positive", nil)
	}
	id, err := newEntryID(req.ID)
	if err != nil {
		return Credit{}, err
	}
	issuedOn := todayUTC()
	if strings.TrimSpace(req.IssuedOn) != "" {
		issuedOn, err = parseDate(req.IssuedOn)
		if err != nil {
			return Credit{}, apierror.Validation("Invalid issued_on", nil)
		}
	}
	var dueOn *time.Time
	if strings.TrimSpace(req.DueOn) != "" {
		due, err := parseDate(req.DueOn)
		if err != nil {
			return Credit{}, apierror.Validation("Invalid due_on", nil)
		}
		dueOn = &due
	}

	tx, err := s.db.Begin(ctx)
	if err != nil {
		return Credit{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var customerExists bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS(SELECT 1 FROM customers WHERE id=$1 AND business_id=$2)
	`, req.CustomerID, principal.BusinessID).Scan(&customerExists); err != nil {
		return Credit{}, err
	}
	if !customerExists {
		return Credit{}, apierror.Validation("Invalid customer_id", map[string]any{"customer_id": req.CustomerID})
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO credits (id, business_id, customer_id, principal_santim, balance_santim, issued_on, due_on, status)
		VALUES ($1,$2,$3,$4,$4,$5,$6,'open')
	`, id, principal.BusinessID, req.CustomerID, req.PrincipalSantim, issuedOn, dueOn)
	if err != nil {
		if isUniqueViolation(err) {
			return Credit{}, apierror.New(http.StatusConflict, "IDEMPOTENCY_MISMATCH", "Credit ID was already used", nil, nil)
		}
		return Credit{}, err
	}

	entryID, err := uuid.NewV7()
	if err != nil {
		return Credit{}, err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO credit_entries (id, credit_id, business_id, kind, amount_santim, balance_after_santim, by_user, occurred_at)
		VALUES ($1,$2,$3,'issue',$4,$4,$5,$6)
	`, entryID, id, principal.BusinessID, req.PrincipalSantim, principal.UserID, issuedOn)
	if err != nil {
		return Credit{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return Credit{}, err
	}
	return loadCredit(ctx, s.db, principal.BusinessID, id)
}

func (s *Service) Statement(ctx context.Context, businessID, creditID uuid.UUID) (Statement, error) {
	creditRecord, err := loadCredit(ctx, s.db, businessID, creditID)
	if err != nil {
		return Statement{}, err
	}
	rows, err := s.db.Query(ctx, `
		SELECT id, credit_id, business_id, kind, amount_santim, balance_after_santim, method,
		       money_account_id, verification_id, reverses_entry_id, by_user, occurred_at, created_at
		FROM credit_entries
		WHERE business_id=$1 AND credit_id=$2
		ORDER BY occurred_at, id
	`, businessID, creditID)
	if err != nil {
		return Statement{}, err
	}
	defer rows.Close()
	entries := make([]CreditEntry, 0)
	for rows.Next() {
		entry, err := scanEntry(rows)
		if err != nil {
			return Statement{}, err
		}
		entries = append(entries, entry)
	}
	if err := rows.Err(); err != nil {
		return Statement{}, err
	}
	return Statement{Credit: creditRecord, Entries: entries}, nil
}

func (s *Service) Aging(ctx context.Context, businessID uuid.UUID, asOf time.Time) (AgingReport, error) {
	if asOf.IsZero() {
		asOf = time.Now().UTC()
	}
	loc, err := time.LoadLocation("Africa/Addis_Ababa")
	if err != nil {
		return AgingReport{}, err
	}
	y, m, d := asOf.In(loc).Date()
	asOfDate := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)

	rows, err := s.db.Query(ctx, `
		SELECT bucket, count(*)::bigint, COALESCE(SUM(balance_santim),0)
		FROM (
			SELECT balance_santim,
			       CASE
			         WHEN due_on IS NULL OR due_on >= ($2::date - 7) THEN '0-7'
			         WHEN due_on >= ($2::date - 29) THEN '8-30'
			         ELSE '30+'
			       END AS bucket
			FROM credits
			WHERE business_id=$1 AND balance_santim > 0 AND status <> 'paid'
		) b
		GROUP BY bucket
	`, businessID, asOfDate)
	if err != nil {
		return AgingReport{}, err
	}
	defer rows.Close()

	buckets := map[string]AgingBucket{
		"0-7":  {Bucket: "0-7"},
		"8-30": {Bucket: "8-30"},
		"30+":  {Bucket: "30+"},
	}
	for rows.Next() {
		var bucket AgingBucket
		if err := rows.Scan(&bucket.Bucket, &bucket.CreditCount, &bucket.BalanceSantim); err != nil {
			return AgingReport{}, err
		}
		buckets[bucket.Bucket] = bucket
	}
	if err := rows.Err(); err != nil {
		return AgingReport{}, err
	}

	report := AgingReport{Buckets: make([]AgingBucket, 0, 3)}
	for _, name := range []string{"0-7", "8-30", "30+"} {
		bucket := buckets[name]
		report.Buckets = append(report.Buckets, bucket)
		report.TotalBalanceSantim += bucket.BalanceSantim
	}
	return report, nil
}

type scanner interface {
	Scan(dest ...any) error
}

func loadCredit(ctx context.Context, db dbtx, businessID, id uuid.UUID) (Credit, error) {
	var c Credit
	err := db.QueryRow(ctx, `
		SELECT id, business_id, customer_id, sale_id, principal_santim, balance_santim, issued_on, due_on, status, created_at
		FROM credits WHERE business_id=$1 AND id=$2
	`, businessID, id).Scan(
		&c.ID, &c.BusinessID, &c.CustomerID, &c.SaleID, &c.PrincipalSantim,
		&c.BalanceSantim, &c.IssuedOn, &c.DueOn, &c.Status, &c.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return Credit{}, apierror.NotFound("Credit not found")
	}
	return c, err
}

func loadEntry(ctx context.Context, db dbtx, businessID, id uuid.UUID) (CreditEntry, error) {
	row := db.QueryRow(ctx, `
		SELECT id, credit_id, business_id, kind, amount_santim, balance_after_santim, method,
		       money_account_id, verification_id, reverses_entry_id, by_user, occurred_at, created_at
		FROM credit_entries WHERE business_id=$1 AND id=$2
	`, businessID, id)
	entry, err := scanEntry(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return CreditEntry{}, apierror.NotFound("Credit entry not found")
	}
	return entry, err
}

func scanEntry(row scanner) (CreditEntry, error) {
	var e CreditEntry
	err := row.Scan(
		&e.ID, &e.CreditID, &e.BusinessID, &e.Kind, &e.AmountSantim,
		&e.BalanceAfterSantim, &e.Method, &e.MoneyAccountID, &e.VerificationID,
		&e.ReversesEntryID, &e.ByUser, &e.OccurredAt, &e.CreatedAt,
	)
	return e, err
}

func parseDate(value string) (time.Time, error) {
	v := strings.TrimSpace(value)
	for _, layout := range []string{"2006-01-02", time.RFC3339} {
		parsed, err := time.Parse(layout, v)
		if err == nil {
			y, m, d := parsed.UTC().Date()
			return time.Date(y, m, d, 0, 0, 0, 0, time.UTC), nil
		}
	}
	return time.Time{}, errors.New("invalid date")
}

func todayUTC() time.Time {
	y, m, d := time.Now().UTC().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}
