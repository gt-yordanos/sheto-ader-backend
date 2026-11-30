package admin

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/shetoader/backend/internal/identity"
)

type bootstrapRequest struct {
	Phone    string `json:"phone"`
	Name     string `json:"name"`
	Password string `json:"password"`
	Role     string `json:"role"`
}

type loginRequest struct {
	Phone    string `json:"phone"`
	Password string `json:"password"`
}

type codeRequest struct {
	Code string `json:"code"`
}

type totpLoginRequest struct {
	ChallengeToken string `json:"challenge_token"`
	Code           string `json:"code"`
}

type refreshRequest struct {
	RefreshToken string `json:"refresh_token"`
}

type stepUpRequest struct {
	Password string `json:"password"`
	Code     string `json:"code"`
}

func (h *Handler) bootstrap(c *gin.Context) {
	if !h.svc.cfg.AllowBootstrap {
		writeAPIError(c, http.StatusNotFound, "NOT_FOUND", "Not found", nil)
		return
	}
	var req bootstrapRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeAPIError(c, http.StatusBadRequest, "INVALID_REQUEST", "Invalid request", nil)
		return
	}
	var count int
	if err := h.svc.pool.QueryRow(c.Request.Context(), `SELECT count(*) FROM platform_admins`).Scan(&count); err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	if count > 0 {
		writeAPIError(c, http.StatusConflict, "ADMIN_EXISTS", "Admin already exists", nil)
		return
	}
	if req.Role == "" {
		req.Role = "super_admin"
	}
	admin, err := h.svc.createAdmin(c.Request.Context(), req.Phone, req.Name, req.Password, req.Role)
	if err != nil {
		writeAPIError(c, http.StatusBadRequest, "ADMIN_CREATE_FAILED", "Could not create admin", nil)
		return
	}
	c.JSON(http.StatusCreated, admin)
}

func (h *Handler) login(c *gin.Context) {
	var req loginRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.Phone == "" || req.Password == "" {
		writeAPIError(c, http.StatusBadRequest, "INVALID_REQUEST", "Invalid request", nil)
		return
	}
	admin, passwordHash, err := h.svc.adminByPhone(c.Request.Context(), req.Phone)
	if err != nil || !identity.VerifyPassword(passwordHash, req.Password) || admin.Status != "active" {
		writeAPIError(c, http.StatusUnauthorized, "INVALID_CREDENTIALS", "Invalid credentials", nil)
		return
	}
	if !admin.TOTPEnabled {
		token, _, err := h.svc.tokens.issue(admin.ID, admin.Role, TokenSetup, h.svc.cfg.ChallengeTTL)
		if err != nil {
			writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
			return
		}
		c.JSON(http.StatusOK, gin.H{"status": "totp_setup_required", "setup_token": token})
		return
	}
	token, _, err := h.svc.tokens.issue(admin.ID, admin.Role, TokenChallenge, h.svc.cfg.ChallengeTTL)
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	_ = h.svc.securityEvent(c.Request.Context(), admin.ID, "admin_login", map[string]any{"phone": maskPhone(admin.Phone)})
	c.JSON(http.StatusOK, gin.H{"status": "totp_required", "challenge_token": token})
}

func (h *Handler) totpStart(c *gin.Context) {
	principal, err := h.svc.tokens.parse(challengeToken(c), TokenSetup)
	if err != nil {
		writeAPIError(c, http.StatusUnauthorized, "INVALID_SETUP_TOKEN", "Invalid setup token", nil)
		return
	}
	secret, err := newTOTPSecret()
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	encrypted, err := encryptAdminSecret(h.svc.key, secret)
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	admin, err := h.svc.adminByID(c.Request.Context(), principal.ID)
	if err != nil {
		writeAPIError(c, http.StatusUnauthorized, "INVALID_SETUP_TOKEN", "Invalid setup token", nil)
		return
	}
	if _, err := h.svc.pool.Exec(c.Request.Context(), `
		UPDATE platform_admins SET totp_secret_enc = $1, totp_enabled = false WHERE id = $2`, encrypted, principal.ID); err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	c.JSON(http.StatusOK, gin.H{"secret": secret, "uri": totpURI(secret, admin.Phone), "period": 30, "digits": 6})
}

func (h *Handler) totpVerify(c *gin.Context) {
	principal, err := h.svc.tokens.parse(challengeToken(c), TokenSetup)
	if err != nil {
		writeAPIError(c, http.StatusUnauthorized, "INVALID_SETUP_TOKEN", "Invalid setup token", nil)
		return
	}
	var req codeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeAPIError(c, http.StatusBadRequest, "INVALID_REQUEST", "Invalid request", nil)
		return
	}
	secret, ok := h.totpSecret(c.Request.Context(), principal.ID)
	if !ok || !verifyTOTP(secret, req.Code, time.Now().UTC()) {
		writeAPIError(c, http.StatusBadRequest, "INVALID_TOTP", "Invalid code", nil)
		return
	}
	if _, err := h.svc.pool.Exec(c.Request.Context(), `
		UPDATE platform_admins SET totp_enabled = true WHERE id = $1`, principal.ID); err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	admin, err := h.svc.adminByID(c.Request.Context(), principal.ID)
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	pair, err := h.svc.issueTokenPair(c.Request.Context(), admin)
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	c.JSON(http.StatusOK, pair)
}

func (h *Handler) totpLogin(c *gin.Context) {
	var req totpLoginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeAPIError(c, http.StatusBadRequest, "INVALID_REQUEST", "Invalid request", nil)
		return
	}
	principal, err := h.svc.tokens.parse(req.ChallengeToken, TokenChallenge)
	if err != nil {
		writeAPIError(c, http.StatusUnauthorized, "INVALID_CHALLENGE", "Invalid challenge", nil)
		return
	}
	secret, ok := h.totpSecret(c.Request.Context(), principal.ID)
	if !ok || !verifyTOTP(secret, req.Code, time.Now().UTC()) {
		writeAPIError(c, http.StatusBadRequest, "INVALID_TOTP", "Invalid code", nil)
		return
	}
	admin, err := h.svc.adminByID(c.Request.Context(), principal.ID)
	if err != nil || admin.Status != "active" {
		writeAPIError(c, http.StatusUnauthorized, "ADMIN_UNAUTHORIZED", "Admin account is inactive", nil)
		return
	}
	pair, err := h.svc.issueTokenPair(c.Request.Context(), admin)
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	c.JSON(http.StatusOK, pair)
}

func (h *Handler) refresh(c *gin.Context) {
	var req refreshRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.RefreshToken == "" {
		writeAPIError(c, http.StatusBadRequest, "INVALID_REQUEST", "Invalid request", nil)
		return
	}
	pair, err := h.svc.refreshTokens(c.Request.Context(), req.RefreshToken)
	if err != nil {
		if errors.Is(err, ErrTokenReuse) {
			writeAPIError(c, http.StatusUnauthorized, "TOKEN_REUSE", "Refresh token reuse detected", nil)
			return
		}
		writeAPIError(c, http.StatusUnauthorized, "INVALID_REFRESH", "Invalid refresh token", nil)
		return
	}
	c.JSON(http.StatusOK, pair)
}

func (h *Handler) logout(c *gin.Context) {
	var req refreshRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.RefreshToken == "" {
		writeAPIError(c, http.StatusBadRequest, "INVALID_REQUEST", "Invalid request", nil)
		return
	}
	_, err := h.svc.pool.Exec(c.Request.Context(), `
		UPDATE refresh_tokens SET revoked_at = now()
		WHERE subject_type = 'admin' AND token_hash = $1 AND revoked_at IS NULL`, hashRefreshToken(req.RefreshToken))
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) stepUp(c *gin.Context) {
	principal, _ := CurrentAdmin(c)
	var req stepUpRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeAPIError(c, http.StatusBadRequest, "INVALID_REQUEST", "Invalid request", nil)
		return
	}
	passwordHash, err := h.svc.passwordHashByID(c.Request.Context(), principal.ID)
	if err != nil || !identity.VerifyPassword(passwordHash, req.Password) {
		writeAPIError(c, http.StatusUnauthorized, "STEP_UP_FAILED", "Step-up failed", nil)
		return
	}
	secret, ok := h.totpSecret(c.Request.Context(), principal.ID)
	if !ok || !verifyTOTP(secret, req.Code, time.Now().UTC()) {
		writeAPIError(c, http.StatusUnauthorized, "STEP_UP_FAILED", "Step-up failed", nil)
		return
	}
	token, _, err := h.svc.tokens.issue(principal.ID, principal.Role, TokenStepUp, h.svc.cfg.StepUpTTL)
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	c.JSON(http.StatusOK, gin.H{"step_up_token": token, "expires_in": int(h.svc.cfg.StepUpTTL.Seconds())})
}

func (h *Handler) totpSecret(ctx context.Context, adminID uuid.UUID) (string, bool) {
	var encrypted []byte
	err := h.svc.pool.QueryRow(ctx, `
		SELECT totp_secret_enc FROM platform_admins WHERE id = $1`, adminID).Scan(&encrypted)
	if err != nil || len(encrypted) == 0 {
		return "", false
	}
	secret, err := decryptAdminSecret(h.svc.key, encrypted)
	if err != nil {
		return "", false
	}
	return secret, true
}

func (h *Handler) sessions(c *gin.Context) {
	principal, _ := CurrentAdmin(c)
	items, err := h.svc.sessions(c.Request.Context(), principal.ID)
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

func (h *Handler) revokeSession(c *gin.Context) {
	principal, _ := CurrentAdmin(c)
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		writeAPIError(c, http.StatusBadRequest, "INVALID_REQUEST", "Invalid request", nil)
		return
	}
	if err := h.svc.revokeSession(c.Request.Context(), principal.ID, id); err != nil {
		writeAPIError(c, http.StatusNotFound, "SESSION_NOT_FOUND", "Session not found", nil)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) me(c *gin.Context) {
	principal, _ := CurrentAdmin(c)
	admin, err := h.svc.adminByID(c.Request.Context(), principal.ID)
	if err != nil {
		writeAPIError(c, http.StatusNotFound, "ADMIN_NOT_FOUND", "Admin not found", nil)
		return
	}
	c.JSON(http.StatusOK, admin)
}

func challengeToken(c *gin.Context) string {
	if value := strings.TrimSpace(c.GetHeader("X-Step-Up-Token")); value != "" {
		return value
	}
	return bearerToken(c.GetHeader("Authorization"))
}

func maskPhone(phone string) string {
	if len(phone) < 4 {
		return "***"
	}
	return phone[:4] + "***" + phone[len(phone)-2:]
}
