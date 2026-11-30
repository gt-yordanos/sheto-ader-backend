package admin

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type priceRequest struct {
	PlanCode      string    `json:"plan_code"`
	Months        int       `json:"months"`
	AmountSantim  int64     `json:"amount_santim"`
	EffectiveFrom time.Time `json:"effective_from"`
	Reason        string    `json:"reason"`
}

func (h *Handler) plans(c *gin.Context) {
	rows, err := h.svc.pool.Query(c.Request.Context(), `
		SELECT code, name, max_users, sort, active FROM plans ORDER BY sort`)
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

func (h *Handler) prices(c *gin.Context) {
	rows, err := h.svc.pool.Query(c.Request.Context(), `
		SELECT DISTINCT ON (plan_code, months)
			id, plan_code, months, amount_santim, effective_from, reason, created_at
		FROM plan_prices ORDER BY plan_code, months, effective_from DESC`)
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

func (h *Handler) priceHistory(c *gin.Context) {
	rows, err := h.svc.pool.Query(c.Request.Context(), `
		SELECT id, plan_code, months, amount_santim, effective_from, reason, created_at, created_by
		FROM plan_prices ORDER BY effective_from DESC LIMIT 200`)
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

func (h *Handler) createPrice(c *gin.Context) {
	var req priceRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.PlanCode == "" || req.AmountSantim <= 0 || req.Reason == "" {
		writeAPIError(c, http.StatusBadRequest, "INVALID_REQUEST", "Invalid request", nil)
		return
	}
	if req.Months != 1 && req.Months != 3 && req.Months != 6 && req.Months != 12 {
		writeAPIError(c, http.StatusBadRequest, "INVALID_MONTHS", "Invalid duration", nil)
		return
	}
	if req.EffectiveFrom.IsZero() {
		req.EffectiveFrom = time.Now().UTC()
	}
	ctx := c.Request.Context()
	principal, _ := CurrentAdmin(c)
	id, err := uuid.NewV7()
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	_, err = h.svc.pool.Exec(ctx, `
		INSERT INTO plan_prices (id, plan_code, months, amount_santim, effective_from, created_by, reason)
		VALUES ($1, $2, $3, $4, $5, $6, $7)`, id, req.PlanCode, req.Months, req.AmountSantim, req.EffectiveFrom, principal.ID, req.Reason)
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	if err := h.svc.Audit(ctx, c, principal, "price.create", "plan_prices", id.String(), nil, req); err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	_ = h.svc.securityEvent(ctx, principal.ID, "price_changed", map[string]any{"plan": req.PlanCode, "months": req.Months})
	c.JSON(http.StatusCreated, gin.H{"id": id})
}
