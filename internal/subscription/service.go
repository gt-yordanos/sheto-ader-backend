package subscription

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shetoader/backend/internal/identity"
	"github.com/shetoader/backend/internal/platform/apierror"
	"github.com/shetoader/backend/internal/platform/entitlement"
	"github.com/shetoader/backend/internal/verify"
)

type Plan struct {
	Code     string  `json:"code"`
	Name     string  `json:"name"`
	MaxUsers *int    `json:"max_users"`
	Sort     int     `json:"sort"`
	Active   bool    `json:"active"`
	Prices   []Price `json:"prices"`
}

type Price struct {
	Months       int   `json:"months"`
	AmountSantim int64 `json:"amount_santim"`
}

type Order struct {
	ID           uuid.UUID `json:"id"`
	BusinessID   uuid.UUID `json:"business_id"`
	PlanCode     string    `json:"plan_code"`
	Months       int       `json:"months"`
	AmountSantim int64     `json:"amount_santim"`
	Status       string    `json:"status"`
	ExpiresAt    time.Time `json:"expires_at"`
	CreatedAt    time.Time `json:"created_at"`
}

type CreateOrderRequest struct {
	PlanCode string `json:"plan_code"`
	Months   int    `json:"months"`
}

type AttachPaymentRequest struct {
	VerificationID uuid.UUID `json:"verification_id"`
	ScreenshotKey  string    `json:"screenshot_key,omitempty"`
}

type DowngradeRequest struct {
	PlanCode string `json:"plan_code"`
}

type PaymentResult struct {
	Status       string            `json:"status"`
	OrderID      uuid.UUID         `json:"order_id"`
	Subscription *entitlement.Info `json:"subscription,omitempty"`
}

type verificationRecord struct {
	Provider      string
	Context       string
	Outcome       string
	ReceiverMatch string
	CanonicalRef  string
	AmountSantim  int64
}

type sqlExecutor interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

type Service struct {
	pool *pgxpool.Pool
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool}
}

func (s *Service) ListPlans(ctx context.Context) ([]Plan, error) {
	if s == nil || s.pool == nil {
		return nil, serviceUnavailable()
	}
	rows, err := s.pool.Query(ctx, `
SELECT code, name, max_users, sort, active
FROM plans
WHERE active = true
ORDER BY sort, code`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	plans := make([]Plan, 0)
	for rows.Next() {
		var plan Plan
		var maxUsers sql.NullInt64
		if err := rows.Scan(&plan.Code, &plan.Name, &maxUsers, &plan.Sort, &plan.Active); err != nil {
			return nil, err
		}
		if maxUsers.Valid {
			value := int(maxUsers.Int64)
			plan.MaxUsers = &value
		}
		plans = append(plans, plan)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range plans {
		prices, err := s.listPrices(ctx, plans[i].Code)
		if err != nil {
			return nil, err
		}
		plans[i].Prices = prices
	}
	return plans, nil
}

func (s *Service) listPrices(ctx context.Context, planCode string) ([]Price, error) {
	rows, err := s.pool.Query(ctx, `
SELECT DISTINCT ON (months) months, amount_santim
FROM plan_prices
WHERE plan_code = $1 AND effective_from <= now()
ORDER BY months, effective_from DESC, created_at DESC, id DESC`, planCode)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	prices := make([]Price, 0)
	for rows.Next() {
		var price Price
		if err := rows.Scan(&price.Months, &price.AmountSantim); err != nil {
			return nil, err
		}
		prices = append(prices, price)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return prices, nil
}

func (s *Service) CreateOrder(ctx context.Context, principal identity.Principal, request CreateOrderRequest) (Order, error) {
	if s == nil || s.pool == nil {
		return Order{}, serviceUnavailable()
	}
	if principal.BusinessID == uuid.Nil || principal.UserID == uuid.Nil {
		return Order{}, apierror.Validation("invalid principal", nil)
	}
	if strings.TrimSpace(request.PlanCode) == "" || !validMonths(request.Months) {
		return Order{}, apierror.Validation("invalid plan or duration", nil)
	}
	order := Order{}
	err := s.pool.QueryRow(ctx, `
SELECT pp.amount_santim
FROM plans p
JOIN plan_prices pp ON pp.plan_code = p.code
WHERE p.code = $1 AND pp.months = $2 AND p.active = true AND pp.effective_from <= now()
ORDER BY pp.effective_from DESC, pp.created_at DESC, pp.id DESC
LIMIT 1`, request.PlanCode, request.Months).Scan(&order.AmountSantim)
	if errors.Is(err, pgx.ErrNoRows) {
		return Order{}, apierror.NotFound("plan or price not available")
	}
	if err != nil {
		return Order{}, err
	}
	now := time.Now().UTC()
	order.ID, err = uuid.NewV7()
	if err != nil {
		return Order{}, err
	}
	order.BusinessID = principal.BusinessID
	order.PlanCode = request.PlanCode
	order.Months = request.Months
	order.Status = "pending"
	order.ExpiresAt = now.Add(time.Hour)
	order.CreatedAt = now
	_, err = s.pool.Exec(ctx, `
INSERT INTO sub_orders (id, business_id, plan_code, months, amount_santim, status, created_by, expires_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		order.ID, order.BusinessID, order.PlanCode, order.Months, order.AmountSantim, order.Status, principal.UserID, order.ExpiresAt)
	if err != nil {
		return Order{}, err
	}
	return order, nil
}

func (s *Service) AttachPayment(ctx context.Context, principal identity.Principal, orderID uuid.UUID, request AttachPaymentRequest) (PaymentResult, error) {
	if s == nil || s.pool == nil {
		return PaymentResult{}, serviceUnavailable()
	}
	if orderID == uuid.Nil || request.VerificationID == uuid.Nil {
		return PaymentResult{}, apierror.Validation("invalid order or verification id", nil)
	}
	order := Order{}
	err := s.pool.QueryRow(ctx, `
SELECT id, business_id, plan_code, months, amount_santim, status, expires_at, created_at
FROM sub_orders
WHERE id = $1 AND business_id = $2`, orderID, principal.BusinessID).
		Scan(&order.ID, &order.BusinessID, &order.PlanCode, &order.Months, &order.AmountSantim, &order.Status, &order.ExpiresAt, &order.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return PaymentResult{}, apierror.NotFound("order not found")
	}
	if err != nil {
		return PaymentResult{}, err
	}
	verification, err := s.findVerification(ctx, request.VerificationID, principal.BusinessID)
	if errors.Is(err, pgx.ErrNoRows) {
		return PaymentResult{}, apierror.NotFound("verification not found")
	}
	if err != nil {
		return PaymentResult{}, err
	}
	if verification.ReceiverMatch == "none" {
		return PaymentResult{}, apierror.New(http.StatusConflict, "VERIFY_RECEIVER_MISMATCH", "Receiver does not match", nil, nil)
	}
	autoApprove := verification.Context == "subscription" &&
		verification.Outcome == "verified" &&
		verification.ReceiverMatch == "strong" &&
		verification.AmountSantim == order.AmountSantim &&
		strings.TrimSpace(verification.CanonicalRef) != "" &&
		strings.TrimSpace(verification.Provider) != ""
	if !autoApprove {
		err = s.insertPayment(ctx, s.pool, orderID, request.VerificationID, request.ScreenshotKey, "pending_review")
		if err != nil {
			return PaymentResult{}, err
		}
		return PaymentResult{Status: "pending_review", OrderID: orderID}, nil
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return PaymentResult{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	claim, err := verify.Claim(ctx, tx, verification.Provider, verification.CanonicalRef, principal.BusinessID, "subscription", orderID)
	if err != nil {
		return PaymentResult{}, err
	}
	if !claim.Won {
		if claim.Owner.Exists && claim.Owner.SameBusiness && claim.Owner.RefID == orderID {
			info, err := entitlement.Get(ctx, tx, principal.BusinessID)
			if err != nil {
				return PaymentResult{}, err
			}
			if err := tx.Commit(ctx); err != nil {
				return PaymentResult{}, err
			}
			return PaymentResult{Status: "auto_approved", OrderID: orderID, Subscription: &info}, nil
		}
		return PaymentResult{}, apierror.New(http.StatusConflict, "DUPLICATE_RECEIPT", "Receipt already claimed", nil, nil)
	}
	tag, err := tx.Exec(ctx, `
UPDATE sub_orders SET status = 'paid'
WHERE id = $1 AND business_id = $2 AND status = 'pending'`, orderID, principal.BusinessID)
	if err != nil {
		return PaymentResult{}, err
	}
	if tag.RowsAffected() != 1 {
		var state string
		err := tx.QueryRow(ctx, `SELECT status FROM sub_orders WHERE id = $1 AND business_id = $2`, orderID, principal.BusinessID).Scan(&state)
		if err != nil {
			return PaymentResult{}, err
		}
		if state == "paid" {
			var subscriptionID uuid.UUID
			err = tx.QueryRow(ctx, `SELECT id FROM subscriptions WHERE order_id = $1`, orderID).Scan(&subscriptionID)
			if err == nil {
				info, err := entitlement.Get(ctx, tx, principal.BusinessID)
				if err != nil {
					return PaymentResult{}, err
				}
				if err := tx.Commit(ctx); err != nil {
					return PaymentResult{}, err
				}
				return PaymentResult{Status: "auto_approved", OrderID: orderID, Subscription: &info}, nil
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return PaymentResult{}, err
			}
		}
		return PaymentResult{}, apierror.New(http.StatusConflict, "ORDER_NOT_PENDING", "Order is not pending", nil, nil)
	}

	now := time.Now().UTC()
	var subscriptionID uuid.UUID
	newSubscriptionID, err := uuid.NewV7()
	if err != nil {
		return PaymentResult{}, err
	}
	err = tx.QueryRow(ctx, `
INSERT INTO subscriptions (id, business_id, order_id, plan_code, months, price_paid_santim, starts_at, ends_at, source)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 'payment')
ON CONFLICT (order_id) DO NOTHING
RETURNING id`, newSubscriptionID, principal.BusinessID, orderID, order.PlanCode, order.Months, order.AmountSantim, now, now.AddDate(0, order.Months, 0)).Scan(&subscriptionID)
	if errors.Is(err, pgx.ErrNoRows) {
		err = tx.QueryRow(ctx, `SELECT id FROM subscriptions WHERE order_id = $1`, orderID).Scan(&subscriptionID)
	}
	if err != nil {
		return PaymentResult{}, err
	}
	if err := s.insertPayment(ctx, tx, orderID, request.VerificationID, request.ScreenshotKey, "auto_approved"); err != nil {
		return PaymentResult{}, err
	}
	info, err := entitlement.Get(ctx, tx, principal.BusinessID)
	if err != nil {
		return PaymentResult{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return PaymentResult{}, err
	}
	return PaymentResult{Status: "auto_approved", OrderID: orderID, Subscription: &info}, nil
}

func (s *Service) findVerification(ctx context.Context, id uuid.UUID, businessID uuid.UUID) (verificationRecord, error) {
	var provider sql.NullString
	var contextValue string
	var outcome string
	var receiverMatch sql.NullString
	var canonicalRef sql.NullString
	var amount sql.NullInt64
	err := s.pool.QueryRow(ctx, `
SELECT provider, context, outcome, receiver_match, canonical_ref, amount_santim
FROM verifications
WHERE id = $1 AND business_id = $2`, id, businessID).
		Scan(&provider, &contextValue, &outcome, &receiverMatch, &canonicalRef, &amount)
	if err != nil {
		return verificationRecord{}, err
	}
	verification := verificationRecord{
		Provider:      provider.String,
		Context:       contextValue,
		Outcome:       outcome,
		ReceiverMatch: receiverMatch.String,
		CanonicalRef:  canonicalRef.String,
	}
	if amount.Valid {
		verification.AmountSantim = amount.Int64
	}
	return verification, nil
}

func (s *Service) insertPayment(ctx context.Context, db sqlExecutor, orderID uuid.UUID, verificationID uuid.UUID, screenshotKey string, status string) error {
	var existing int64
	err := db.QueryRow(ctx, `
SELECT count(*) FROM sub_payments WHERE order_id = $1 AND verification_id = $2 AND status = $3`, orderID, verificationID, status).Scan(&existing)
	if err != nil {
		return err
	}
	if existing > 0 {
		return nil
	}
	paymentID, err := uuid.NewV7()
	if err != nil {
		return err
	}
	_, err = db.Exec(ctx, `
INSERT INTO sub_payments (id, order_id, verification_id, screenshot_key, status)
VALUES ($1, $2, $3, $4, $5)`, paymentID, orderID, verificationID, nullableText(screenshotKey), status)
	return err
}

func (s *Service) GetSubscription(ctx context.Context, businessID uuid.UUID) (entitlement.Info, error) {
	if s == nil || s.pool == nil {
		return entitlement.Info{}, serviceUnavailable()
	}
	return entitlement.Get(ctx, s.pool, businessID)
}

func (s *Service) Downgrade(ctx context.Context, businessID uuid.UUID, planCode string) (entitlement.Info, error) {
	if s == nil || s.pool == nil {
		return entitlement.Info{}, serviceUnavailable()
	}
	if strings.TrimSpace(planCode) == "" {
		return entitlement.Info{}, apierror.Validation("invalid plan code", nil)
	}
	info, err := entitlement.Get(ctx, s.pool, businessID)
	if err != nil {
		return entitlement.Info{}, err
	}
	if info.PlanCode == planCode {
		return info, nil
	}
	var maxUsers sql.NullInt64
	var active bool
	err = s.pool.QueryRow(ctx, `SELECT max_users, active FROM plans WHERE code = $1`, planCode).Scan(&maxUsers, &active)
	if errors.Is(err, pgx.ErrNoRows) {
		return entitlement.Info{}, apierror.NotFound("plan not found")
	}
	if err != nil {
		return entitlement.Info{}, err
	}
	if !active {
		return entitlement.Info{}, apierror.Validation("plan is not active", nil)
	}
	if maxUsers.Valid && int64(info.SeatsUsed) > maxUsers.Int64 {
		return entitlement.Info{}, apierror.New(http.StatusConflict, "DOWNGRADE_BLOCKED_SEATS", "Active seats exceed plan limit", nil, nil)
	}
	now := time.Now().UTC()
	endsAt := now
	if info.EndsAt != nil && info.EndsAt.After(now) {
		endsAt = *info.EndsAt
	}
	subscriptionID, err := uuid.NewV7()
	if err != nil {
		return entitlement.Info{}, err
	}
	_, err = s.pool.Exec(ctx, `
INSERT INTO subscriptions (id, business_id, plan_code, starts_at, ends_at, source)
VALUES ($1, $2, $3, $4, $5, 'admin_grant')`, subscriptionID, businessID, planCode, now, endsAt)
	if err != nil {
		return entitlement.Info{}, err
	}
	return entitlement.Get(ctx, s.pool, businessID)
}

func validMonths(months int) bool {
	switch months {
	case 1, 3, 6, 12:
		return true
	default:
		return false
	}
}

func nullableText(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func serviceUnavailable() error {
	return apierror.New(http.StatusInternalServerError, "INTERNAL", "Service unavailable", nil, nil)
}
