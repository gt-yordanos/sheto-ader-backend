package admin

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type grantRequest struct {
	BusinessID uuid.UUID `json:"business_id"`
	PlanCode   string    `json:"plan_code"`
	Months     int       `json:"months"`
	Reason     string    `json:"reason"`
}

func (h *Handler) subscriptions(c *gin.Context) {
	state := c.Query("state")
	plan := c.Query("plan")
	rows, err := h.svc.pool.Query(c.Request.Context(), `
		SELECT s.id, s.business_id, b.name AS business_name, s.plan_code, s.months,
			s.starts_at, s.ends_at, s.source, s.price_paid_santim
		FROM subscriptions s JOIN businesses b ON b.id = s.business_id
		WHERE ($1 = '' OR $1 = CASE
			WHEN s.ends_at > now() AND s.ends_at <= now() + interval '7 days' THEN 'expiring'
			WHEN s.ends_at <= now() THEN 'expired'
			WHEN s.ends_at > now() THEN 'active' END)
		AND ($2 = '' OR s.plan_code = $2)
		ORDER BY s.ends_at DESC LIMIT 200`, state, plan)
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	items, err := pgx.CollectRows(rows, pgx.RowToMap)
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *Handler) grantSubscription(c *gin.Context) {
	var req grantRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.BusinessID == uuid.Nil || req.PlanCode == "" {
		writeAPIError(c, http.StatusBadRequest, "INVALID_REQUEST", "Invalid request", nil)
		return
	}
	if req.Months != 1 && req.Months != 3 && req.Months != 6 && req.Months != 12 {
		writeAPIError(c, http.StatusBadRequest, "INVALID_MONTHS", "Invalid subscription duration", nil)
		return
	}
	ctx := c.Request.Context()
	var exists bool
	if err := h.svc.pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM plans WHERE code = $1 AND active = true)`, req.PlanCode).Scan(&exists); err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	if !exists {
		writeAPIError(c, http.StatusNotFound, "PLAN_NOT_FOUND", "Plan not found", nil)
		return
	}
	id, err := uuid.NewV7()
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	startsAt := time.Now().UTC()
	endsAt := startsAt.AddDate(0, req.Months, 0)
	_, err = h.svc.pool.Exec(ctx, `
		INSERT INTO subscriptions (id, business_id, plan_code, months, price_paid_santim, starts_at, ends_at, source)
		VALUES ($1, $2, $3, $4, 0, $5, $6, 'admin_grant')`, id, req.BusinessID, req.PlanCode, req.Months, startsAt, endsAt)
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	principal, _ := CurrentAdmin(c)
	after := gin.H{"business_id": req.BusinessID, "plan_code": req.PlanCode, "months": req.Months, "reason": req.Reason}
	if err := h.svc.Audit(ctx, c, principal, "subscription.admin_grant", "subscriptions", id.String(), nil, after); err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"id": id, "business_id": req.BusinessID, "plan_code": req.PlanCode, "ends_at": endsAt})
}

type reviewRequest struct {
	Note string `json:"note"`
}

func (h *Handler) payments(c *gin.Context) {
	rows, err := h.svc.pool.Query(c.Request.Context(), `
		SELECT p.id, p.status, p.verification_id, p.screenshot_key, p.note, p.created_at,
			o.id AS order_id, o.business_id, b.name AS business_name, o.plan_code, o.months, o.amount_santim
		FROM sub_payments p JOIN sub_orders o ON o.id = p.order_id
		JOIN businesses b ON b.id = o.business_id
		WHERE p.status = 'pending_review' ORDER BY p.created_at LIMIT 200`)
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	items, err := pgx.CollectRows(rows, pgx.RowToMap)
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *Handler) approvePayment(c *gin.Context) {
	h.reviewPayment(c, "approved")
}

func (h *Handler) rejectPayment(c *gin.Context) {
	h.reviewPayment(c, "rejected")
}

func (h *Handler) reviewPayment(c *gin.Context, status string) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		writeAPIError(c, http.StatusBadRequest, "INVALID_REQUEST", "Invalid request", nil)
		return
	}
	var req reviewRequest
	_ = c.ShouldBindJSON(&req)
	ctx := c.Request.Context()
	principal, _ := CurrentAdmin(c)
	tx, err := h.svc.pool.Begin(ctx)
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var orderID uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT order_id FROM sub_payments WHERE id = $1 AND status = 'pending_review'`, id).Scan(&orderID); err != nil {
		writeAPIError(c, http.StatusNotFound, "PAYMENT_NOT_FOUND", "Payment not found", nil)
		return
	}
	var businessID uuid.UUID
	var planCode string
	var months int
	var amount int64
	if err := tx.QueryRow(ctx, `
		SELECT business_id, plan_code, months, amount_santim FROM sub_orders WHERE id = $1`, orderID).Scan(
		&businessID, &planCode, &months, &amount); err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	if _, err := tx.Exec(ctx, `
		UPDATE sub_payments SET status = $1, reviewed_by = $2, reviewed_at = now(), note = $3 WHERE id = $4`,
		status, principal.ID, req.Note, id); err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	if status == "approved" {
		if _, err := tx.Exec(ctx, `UPDATE sub_orders SET status = 'paid' WHERE id = $1`, orderID); err != nil {
			writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
			return
		}
		subID, err := uuid.NewV7()
		if err != nil {
			writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
			return
		}
		startsAt := time.Now().UTC()
		_, err = tx.Exec(ctx, `
			INSERT INTO subscriptions (id, business_id, order_id, plan_code, months, price_paid_santim, starts_at, ends_at, source)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 'payment')
			ON CONFLICT (order_id) DO NOTHING`,
			subID, businessID, orderID, planCode, months, amount, startsAt, startsAt.AddDate(0, months, 0))
		if err != nil {
			writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
			return
		}
	} else if _, err := tx.Exec(ctx, `UPDATE sub_orders SET status = 'rejected' WHERE id = $1`, orderID); err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	if err := h.svc.Audit(ctx, c, principal, "payment."+status, "sub_payments", id.String(), nil, gin.H{"status": status, "note": req.Note}); err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	c.Status(http.StatusNoContent)
}
