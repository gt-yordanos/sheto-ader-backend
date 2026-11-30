package admin

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type configValidation struct {
	Config  map[string]any
	Version int
	Valid   bool
}

func (h *Handler) providers(c *gin.Context) {
	rows, err := h.svc.pool.Query(c.Request.Context(), `
		SELECT p.code, p.name, p.kind, p.status, p.geo_restricted, p.egress, p.priority,
			COALESCE(v.enabled_variants, 0) AS enabled_variants,
			COALESCE(v.variant_count, 0) AS variant_count
		FROM providers p
		LEFT JOIN (
			SELECT provider_code, count(*) AS variant_count, count(*) FILTER (WHERE enabled) AS enabled_variants
			FROM provider_variants GROUP BY provider_code
		) v ON v.provider_code = p.code
		ORDER BY p.priority, p.code`)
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

func (h *Handler) providerVariants(c *gin.Context) {
	rows, err := h.svc.pool.Query(c.Request.Context(), `
		SELECT v.id, v.provider_code, v.variant_code, v.generation, v.input_modes,
			v.enabled, v.active_version, v.updated_at,
			(SELECT count(*) FROM provider_fixtures f WHERE f.variant_code = v.variant_code) AS fixture_count,
			(SELECT state FROM provider_variant_versions x
			 WHERE x.variant_code = v.variant_code ORDER BY x.version DESC LIMIT 1) AS latest_state
		FROM provider_variants v
		WHERE v.provider_code = $1
		ORDER BY v.generation DESC, v.variant_code`, c.Param("code"))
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

func (h *Handler) providerVariant(c *gin.Context) {
	rows, err := h.svc.pool.Query(c.Request.Context(), `
		SELECT v.id, v.provider_code, v.variant_code, v.generation, v.detect_only, v.rewrite_to,
			v.input_modes, v.enabled, v.active_version, v.updated_at,
			p.status AS provider_status,
			ph.checked_at, ph.shape_ok, ph.latency_ms, ph.error,
			(SELECT count(*) FROM provider_fixtures f WHERE f.variant_code = v.variant_code) AS fixture_count,
			(SELECT count(*) FROM verifications x WHERE x.variant = v.variant_code AND x.outcome = 'verified') AS verified_count,
			(SELECT count(*) FROM verifications x WHERE x.variant = v.variant_code AND x.outcome = 'not_verified') AS not_found_count
		FROM provider_variants v
		JOIN providers p ON p.code = v.provider_code
		LEFT JOIN LATERAL (
			SELECT checked_at, shape_ok, latency_ms, error FROM provider_health
			WHERE variant_code = v.variant_code ORDER BY checked_at DESC LIMIT 1
		) ph ON true
		WHERE v.variant_code = $1`, c.Param("variant"))
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	items, err := pgx.CollectRows(rows, pgx.RowToMap)
	if err != nil || len(items) == 0 {
		writeAPIError(c, http.StatusNotFound, "VARIANT_NOT_FOUND", "Variant not found", nil)
		return
	}
	c.JSON(http.StatusOK, items[0])
}

func (h *Handler) providerFixtures(c *gin.Context) {
	rows, err := h.svc.pool.Query(c.Request.Context(), `
		SELECT id, label, input, response_status, response_headers, expected, is_old_receipt, created_at
		FROM provider_fixtures WHERE variant_code = $1 ORDER BY created_at DESC`, c.Param("variant"))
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

type fixtureRequest struct {
	Label           string         `json:"label"`
	Input           map[string]any `json:"input"`
	ResponseBody    []byte         `json:"response_body"`
	ResponseStatus  int            `json:"response_status"`
	ResponseHeaders map[string]any `json:"response_headers"`
	Expected        map[string]any `json:"expected"`
	IsOldReceipt    bool           `json:"is_old_receipt"`
}

func (h *Handler) createProviderFixture(c *gin.Context) {
	var req fixtureRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.Label == "" || len(req.Expected) == 0 {
		writeAPIError(c, http.StatusBadRequest, "INVALID_REQUEST", "Invalid request", nil)
		return
	}
	id, err := uuid.NewV7()
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	_, err = h.svc.pool.Exec(c.Request.Context(), `
		INSERT INTO provider_fixtures
			(id, variant_code, label, input, response_body, response_status, response_headers, expected, is_old_receipt)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		id, c.Param("variant"), req.Label, jsonBytes(req.Input), req.ResponseBody, req.ResponseStatus,
		jsonBytes(req.ResponseHeaders), jsonBytes(req.Expected), req.IsOldReceipt)
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"id": id})
}

func (h *Handler) testProvider(c *gin.Context) {
	ctx := c.Request.Context()
	var count int
	if err := h.svc.pool.QueryRow(ctx, `
		SELECT count(*) FROM provider_fixtures WHERE variant_code = $1`, c.Param("variant")).Scan(&count); err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	if count == 0 {
		writeAPIError(c, http.StatusBadRequest, "NO_FIXTURES", "No fixtures configured", nil)
		return
	}
	rows, err := h.svc.pool.Query(ctx, `
		SELECT id, label, input, response_status, expected FROM provider_fixtures
		WHERE variant_code = $1 ORDER BY created_at DESC LIMIT 20`, c.Param("variant"))
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	items, err := pgx.CollectRows(rows, pgx.RowToMap)
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	c.JSON(http.StatusOK, gin.H{"mode": "fixtures", "items": items, "outbound_calls": 0})
}

func (h *Handler) publishVariant(c *gin.Context) {
	variant := c.Param("variant")
	ctx := c.Request.Context()
	var req struct {
		Note string `json:"note"`
	}
	_ = c.ShouldBindJSON(&req)
	valid, err := h.validateVariantForPublish(ctx, variant)
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	if !valid.Valid {
		writeAPIError(c, http.StatusBadRequest, "PUBLISH_CHECK_FAILED", "Config or fixtures failed validation", gin.H{"version": valid.Version})
		return
	}
	principal, _ := CurrentAdmin(c)
	tx, err := h.svc.pool.Begin(ctx)
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `
		UPDATE provider_variant_versions SET state = 'rolled_back'
		WHERE variant_code = $1 AND state = 'published'`, variant); err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	if _, err := tx.Exec(ctx, `
		UPDATE provider_variant_versions
		SET state = 'published', published_by = $1, published_at = now(), note = $2
		WHERE variant_code = $3 AND version = $4`, principal.ID, req.Note, variant, valid.Version); err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	if _, err := tx.Exec(ctx, `
		UPDATE provider_variants SET active_version = $1, enabled = true, updated_at = now()
		WHERE variant_code = $2`, valid.Version, variant); err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	if err := h.svc.Audit(ctx, c, principal, "provider.publish", "provider_variants", variant, nil, gin.H{"version": valid.Version}); err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	c.JSON(http.StatusOK, gin.H{"variant_code": variant, "version": valid.Version, "enabled": true})
}

func (h *Handler) validateVariantForPublish(ctx context.Context, variant string) (configValidation, error) {
	var raw []byte
	result := configValidation{}
	err := h.svc.pool.QueryRow(ctx, `
		SELECT version, config FROM provider_variant_versions
		WHERE variant_code = $1 AND state = 'draft' ORDER BY version DESC LIMIT 1`, variant).Scan(&result.Version, &raw)
	if err != nil {
		return result, err
	}
	var config map[string]any
	if err := json.Unmarshal(raw, &config); err != nil {
		return result, nil
	}
	result.Config = config
	for _, key := range []string{"detect", "inputs", "request", "response", "mask_rule", "time"} {
		if _, ok := config[key]; !ok {
			return result, nil
		}
	}
	var fixtures int
	if err := h.svc.pool.QueryRow(ctx, `
		SELECT count(*) FROM provider_fixtures WHERE variant_code = $1`, variant).Scan(&fixtures); err != nil {
		return result, err
	}
	result.Valid = fixtures > 0
	return result, nil
}
