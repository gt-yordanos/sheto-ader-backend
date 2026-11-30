package admin

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (h *Handler) businesses(c *gin.Context) {
	limit := intQuery(c, "limit", 50)
	search := "%" + strings.TrimSpace(c.Query("search")) + "%"
	rows, err := h.svc.pool.Query(c.Request.Context(), `
		SELECT b.id, b.name, b.type, b.status, b.created_at,
			COALESCE(u.phone, '') AS owner_phone,
			COALESCE(s.plan_code, '') AS plan_code,
			s.ends_at
		FROM businesses b
		LEFT JOIN memberships m ON m.business_id = b.id AND m.role = 'owner' AND m.status = 'active'
		LEFT JOIN users u ON u.id = m.user_id
		LEFT JOIN LATERAL (
			SELECT plan_code, ends_at FROM subscriptions
			WHERE business_id = b.id ORDER BY ends_at DESC LIMIT 1
		) s ON true
		WHERE b.name ILIKE $1 OR COALESCE(u.phone, '') ILIKE $1
		ORDER BY b.created_at DESC LIMIT $2`, search, limit)
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	items, err := pgx.CollectRows(rows, pgx.RowToMap)
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "next_cursor": ""})
}

func (h *Handler) businessDetail(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		writeAPIError(c, http.StatusBadRequest, "INVALID_REQUEST", "Invalid request", nil)
		return
	}
	ctx := c.Request.Context()
	var business map[string]any
	row, err := h.svc.pool.Query(ctx, `
		SELECT b.id, b.name, b.type, b.status, b.created_at,
			COALESCE(u.phone, '') AS owner_phone, COALESCE(u.name, '') AS owner_name,
			COALESCE(s.plan_code, '') AS plan_code, s.ends_at
		FROM businesses b
		LEFT JOIN memberships m ON m.business_id = b.id AND m.role = 'owner' AND m.status = 'active'
		LEFT JOIN users u ON u.id = m.user_id
		LEFT JOIN LATERAL (
			SELECT plan_code, ends_at FROM subscriptions
			WHERE business_id = b.id ORDER BY ends_at DESC LIMIT 1
		) s ON true
		WHERE b.id = $1`, id)
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	business, err = pgx.CollectOneRow(row, pgx.RowToMap)
	if err != nil {
		writeAPIError(c, http.StatusNotFound, "BUSINESS_NOT_FOUND", "Business not found", nil)
		return
	}
	historyRows, err := h.svc.pool.Query(ctx, `
		SELECT id, plan_code, starts_at, ends_at, source, price_paid_santim
		FROM subscriptions WHERE business_id = $1 ORDER BY ends_at DESC LIMIT 20`, id)
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	history, err := pgx.CollectRows(historyRows, pgx.RowToMap)
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	paymentRows, err := h.svc.pool.Query(ctx, `
		SELECT p.id, p.status, p.created_at, o.amount_santim, o.plan_code, o.months
		FROM sub_payments p JOIN sub_orders o ON o.id = p.order_id
		WHERE o.business_id = $1 ORDER BY p.created_at DESC LIMIT 20`, id)
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	payments, err := pgx.CollectRows(paymentRows, pgx.RowToMap)
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	var teamCount, salesCount, rejectedScans int64
	if err := h.svc.pool.QueryRow(ctx, `
		SELECT
			(SELECT count(*) FROM memberships WHERE business_id = $1 AND status = 'active'),
			(SELECT count(*) FROM sales WHERE business_id = $1),
			(SELECT count(*) FROM verifications WHERE business_id = $1 AND outcome NOT IN ('verified', 'pending'))`, id).Scan(
		&teamCount, &salesCount, &rejectedScans); err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"business": business, "subscription_history": history, "payments": payments,
		"usage": gin.H{"team_members": teamCount, "sales": salesCount}, "rejected_scans": rejectedScans,
	})
}

func (h *Handler) suspendBusiness(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		writeAPIError(c, http.StatusBadRequest, "INVALID_REQUEST", "Invalid request", nil)
		return
	}
	tag, err := h.svc.pool.Exec(c.Request.Context(), `
		UPDATE businesses SET status = 'suspended' WHERE id = $1 AND status = 'active'`, id)
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	if tag.RowsAffected() == 0 {
		writeAPIError(c, http.StatusNotFound, "BUSINESS_NOT_FOUND", "Business not found", nil)
		return
	}
	principal, _ := CurrentAdmin(c)
	if err := h.svc.Audit(c.Request.Context(), c, principal, "business.suspend", "businesses", id.String(), nil, gin.H{"status": "suspended"}); err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) activateBusiness(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		writeAPIError(c, http.StatusBadRequest, "INVALID_REQUEST", "Invalid request", nil)
		return
	}
	tag, err := h.svc.pool.Exec(c.Request.Context(), `
		UPDATE businesses SET status = 'active' WHERE id = $1 AND status = 'suspended'`, id)
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	if tag.RowsAffected() == 0 {
		writeAPIError(c, http.StatusNotFound, "BUSINESS_NOT_FOUND", "Business not found", nil)
		return
	}
	principal, _ := CurrentAdmin(c)
	if err := h.svc.Audit(c.Request.Context(), c, principal, "business.activate", "businesses", id.String(), nil, gin.H{"status": "active"}); err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	c.Status(http.StatusNoContent)
}
