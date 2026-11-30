package admin

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type accountRequest struct {
	Kind         string `json:"kind"`
	ProviderCode string `json:"provider_code"`
	Label        string `json:"label"`
	HolderName   string `json:"holder_name"`
	AcctNumber   string `json:"acct_number"`
	Phone        string `json:"phone"`
	Active       *bool  `json:"active"`
}

func (h *Handler) platformAccounts(c *gin.Context) {
	rows, err := h.svc.pool.Query(c.Request.Context(), `
		SELECT id, kind, provider_code, label, holder_name, acct_last4, phone, active, created_at
		FROM platform_accounts ORDER BY created_at DESC`)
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

func (h *Handler) createPlatformAccount(c *gin.Context) {
	var req accountRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.Label == "" || req.HolderName == "" {
		writeAPIError(c, http.StatusBadRequest, "INVALID_REQUEST", "Invalid request", nil)
		return
	}
	if req.Kind != "bank" && req.Kind != "wallet" {
		writeAPIError(c, http.StatusBadRequest, "INVALID_REQUEST", "Invalid account kind", nil)
		return
	}
	ctx := c.Request.Context()
	principal, _ := CurrentAdmin(c)
	id, err := uuid.NewV7()
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	var encrypted []byte
	var last4 string
	if req.AcctNumber != "" {
		encrypted, err = encryptAdminSecret(h.svc.key, req.AcctNumber)
		if err != nil {
			writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
			return
		}
		if len(req.AcctNumber) > 4 {
			last4 = req.AcctNumber[len(req.AcctNumber)-4:]
		}
	}
	active := true
	if req.Active != nil {
		active = *req.Active
	}
	_, err = h.svc.pool.Exec(ctx, `
		INSERT INTO platform_accounts
			(id, kind, provider_code, label, holder_name, acct_number_enc, acct_last4, phone, active)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		id, req.Kind, req.ProviderCode, req.Label, req.HolderName, encrypted, last4, nullable(req.Phone), active)
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	if err := h.svc.Audit(ctx, c, principal, "platform_account.create", "platform_accounts", id.String(), nil, gin.H{"label": req.Label}); err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"id": id})
}

func (h *Handler) updatePlatformAccount(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		writeAPIError(c, http.StatusBadRequest, "INVALID_REQUEST", "Invalid request", nil)
		return
	}
	var req accountRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeAPIError(c, http.StatusBadRequest, "INVALID_REQUEST", "Invalid request", nil)
		return
	}
	var encrypted []byte
	var last4 *string
	if req.AcctNumber != "" {
		encrypted, err = encryptAdminSecret(h.svc.key, req.AcctNumber)
		if err != nil {
			writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
			return
		}
		value := req.AcctNumber
		if len(value) > 4 {
			value = value[len(value)-4:]
		}
		last4 = &value
	}
	_, err = h.svc.pool.Exec(c.Request.Context(), `
		UPDATE platform_accounts SET
			kind = COALESCE(NULLIF($2, ''), kind),
			provider_code = COALESCE(NULLIF($3, ''), provider_code),
			label = COALESCE(NULLIF($4, ''), label),
			holder_name = COALESCE(NULLIF($5, ''), holder_name),
			acct_number_enc = COALESCE($6, acct_number_enc),
			acct_last4 = COALESCE($7, acct_last4),
			phone = COALESCE(NULLIF($8, ''), phone),
			active = COALESCE($9, active)
		WHERE id = $1`, id, req.Kind, req.ProviderCode, req.Label, req.HolderName, encrypted, last4, req.Phone, req.Active)
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) deletePlatformAccount(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		writeAPIError(c, http.StatusBadRequest, "INVALID_REQUEST", "Invalid request", nil)
		return
	}
	if _, err := h.svc.pool.Exec(c.Request.Context(), `DELETE FROM platform_accounts WHERE id = $1`, id); err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) securityEvents(c *gin.Context) {
	rows, err := h.svc.pool.Query(c.Request.Context(), `
		SELECT id, business_id, user_id, kind, detail, at
		FROM security_events ORDER BY at DESC LIMIT $1`, intQuery(c, "limit", 100))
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

func (h *Handler) auditList(c *gin.Context) {
	rows, err := h.svc.pool.Query(c.Request.Context(), `
		SELECT id, actor_type, actor_id, action, entity, entity_id, before, after, ip, device, at
		FROM audit_log
		WHERE ($1 = '' OR action ILIKE '%' || $1 || '%') AND ($2 = '' OR entity = $2)
		ORDER BY at DESC LIMIT $3`, c.Query("action"), c.Query("entity"), intQuery(c, "limit", 100))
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

func nullable(value string) any {
	if value == "" {
		return nil
	}
	return value
}
