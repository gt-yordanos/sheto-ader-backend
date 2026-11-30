package admin

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
)

func (h *Handler) rollbackVariant(c *gin.Context) {
	variant := c.Param("variant")
	ctx := c.Request.Context()
	principal, _ := CurrentAdmin(c)
	var current int
	if err := h.svc.pool.QueryRow(ctx, `
		SELECT active_version FROM provider_variants WHERE variant_code = $1`, variant).Scan(&current); err != nil {
		writeAPIError(c, http.StatusNotFound, "VARIANT_NOT_FOUND", "Variant not found", nil)
		return
	}
	var previous int
	err := h.svc.pool.QueryRow(ctx, `
		SELECT version FROM provider_variant_versions
		WHERE variant_code = $1 AND version < $2 AND state IN ('published', 'rolled_back')
		ORDER BY version DESC LIMIT 1`, variant, current).Scan(&previous)
	if err != nil {
		writeAPIError(c, http.StatusBadRequest, "NO_PREVIOUS_VERSION", "No previous version to restore", nil)
		return
	}
	tx, err := h.svc.pool.Begin(ctx)
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `
		UPDATE provider_variant_versions SET state = 'rolled_back'
		WHERE variant_code = $1 AND version = $2`, variant, current); err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	if _, err := tx.Exec(ctx, `
		UPDATE provider_variant_versions SET state = 'published' WHERE variant_code = $1 AND version = $2`, variant, previous); err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	if _, err := tx.Exec(ctx, `
		UPDATE provider_variants SET active_version = $1, enabled = true, updated_at = now()
		WHERE variant_code = $2`, previous, variant); err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	if err := h.svc.Audit(ctx, c, principal, "provider.rollback", "provider_variants", variant,
		gin.H{"version": current}, gin.H{"version": previous}); err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	c.JSON(http.StatusOK, gin.H{"variant_code": variant, "version": previous, "enabled": true})
}

func (h *Handler) killSwitch(c *gin.Context) {
	variant := c.Param("variant")
	ctx := c.Request.Context()
	principal, _ := CurrentAdmin(c)
	var before bool
	if err := h.svc.pool.QueryRow(ctx, `SELECT enabled FROM provider_variants WHERE variant_code = $1`, variant).Scan(&before); err != nil {
		writeAPIError(c, http.StatusNotFound, "VARIANT_NOT_FOUND", "Variant not found", nil)
		return
	}
	if _, err := h.svc.pool.Exec(ctx, `
		UPDATE provider_variants SET enabled = false, updated_at = now() WHERE variant_code = $1`, variant); err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	if err := h.svc.Audit(ctx, c, principal, "provider.kill_switch", "provider_variants", variant,
		gin.H{"enabled": before}, gin.H{"enabled": false}); err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	c.JSON(http.StatusOK, gin.H{"variant_code": variant, "enabled": false})
}

type secretRequest struct {
	Value string `json:"value"`
}

func (h *Handler) putSecret(c *gin.Context) {
	var req secretRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.Value == "" {
		writeAPIError(c, http.StatusBadRequest, "INVALID_REQUEST", "Invalid request", nil)
		return
	}
	encrypted, err := encryptAdminSecret(h.svc.key, req.Value)
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	ctx := c.Request.Context()
	principal, _ := CurrentAdmin(c)
	provider := c.Param("provider")
	name := c.Param("name")
	_, err = h.svc.pool.Exec(ctx, `
		INSERT INTO provider_secrets (provider_code, name, value_enc, updated_by, updated_at)
		VALUES ($1, $2, $3, $4, now())
		ON CONFLICT (provider_code, name) DO UPDATE SET
			value_enc = EXCLUDED.value_enc, updated_by = EXCLUDED.updated_by, updated_at = now()`,
		provider, name, encrypted, principal.ID)
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	if err := h.svc.Audit(ctx, c, principal, "secret.write", "provider_secrets", provider+"."+name, nil, gin.H{"name": name}); err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) listSecretNames(c *gin.Context) {
	rows, err := h.svc.pool.Query(c.Request.Context(), `
		SELECT provider_code, name, updated_at FROM provider_secrets ORDER BY provider_code, name`)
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
