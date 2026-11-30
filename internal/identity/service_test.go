package identity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shetoader/backend/internal/platform/config"
	"github.com/shetoader/backend/internal/platform/middleware"
)

var phoneSequence atomic.Uint64

func newTestService(t *testing.T) (*Service, *pgxpool.Pool) {
	t.Helper()
	ctx := context.Background()
	platformCfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	pool, err := pgxpool.New(ctx, platformCfg.DatabaseURL)
	if err != nil {
		t.Fatalf("create pool: %v", err)
	}
	if err := pool.Ping(ctx); err != nil {
		t.Fatalf("ping database: %v", err)
	}
	if _, err := pool.Exec(ctx, `TRUNCATE users, businesses, otp_codes, login_attempts, audit_log, change_log RESTART IDENTITY CASCADE`); err != nil {
		t.Fatalf("clean database: %v", err)
	}
	t.Cleanup(pool.Close)

	service, err := NewService(pool, ServiceConfig{
		AccessTTL:  15 * time.Minute,
		RefreshTTL: 24 * time.Hour,
		ReuseGrace: 0,
		TrialDays:  platformCfg.TrialDays,
	}, platformCfg.JWTPrivateKey, platformCfg.JWTPublicKey, LogSMSSender{})
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	return service, pool
}

func randomPhone() string {
	sequence := phoneSequence.Add(1)
	return fmt.Sprintf("+2519%08d", (time.Now().UnixNano()+int64(sequence))%100000000)
}

func registerInput(phone string) RegisterInput {
	return RegisterInput{
		Phone:        phone,
		Password:     "str0ng-pass",
		Name:         "Test Owner",
		BusinessName: "Test Shop",
		BusinessType: "shop",
		DeviceID:     "",
		Platform:     "android",
		AppVersion:   "1.0.0",
	}
}

func countRows(t *testing.T, pool *pgxpool.Pool, query string, args ...any) int {
	t.Helper()
	var count int
	if err := pool.QueryRow(context.Background(), query, args...).Scan(&count); err != nil {
		t.Fatalf("count rows: %v", err)
	}
	return count
}

func requireDomain(t *testing.T, err error, code string, status int) {
	t.Helper()
	var domain *DomainError
	if !errors.As(err, &domain) {
		t.Fatalf("error = %v, want DomainError %s", err, code)
	}
	if domain.Code != code {
		t.Fatalf("code = %s, want %s", domain.Code, code)
	}
	if domain.Status != status {
		t.Fatalf("status = %d, want %d", domain.Status, status)
	}
}

func TestRegisterCreatesTenant(t *testing.T) {
	service, pool := newTestService(t)
	phone := randomPhone()

	response, err := service.Register(context.Background(), registerInput(phone))
	if err != nil {
		t.Fatalf("Register error = %v", err)
	}
	if response.Role != "owner" {
		t.Fatalf("role = %s, want owner", response.Role)
	}
	if response.Tokens.AccessToken == "" || response.Tokens.RefreshToken == "" {
		t.Fatal("expected access and refresh tokens")
	}
	if countRows(t, pool, `SELECT count(*) FROM users WHERE phone = $1`, phone) != 1 {
		t.Fatal("expected one user")
	}
	if countRows(t, pool, `SELECT count(*) FROM businesses`) != 1 {
		t.Fatal("expected one business")
	}
	if countRows(t, pool, `SELECT count(*) FROM memberships WHERE role = 'owner'`) != 1 {
		t.Fatal("expected one owner membership")
	}
	if countRows(t, pool, `SELECT count(*) FROM business_settings`) != 1 {
		t.Fatal("expected business settings")
	}
	if countRows(t, pool, `SELECT count(*) FROM money_accounts WHERE kind = 'cash'`) != 1 {
		t.Fatal("expected cash account")
	}
	if countRows(t, pool, `SELECT count(*) FROM subscriptions WHERE source = 'trial'`) != 1 {
		t.Fatal("expected trial subscription")
	}
	if countRows(t, pool, `SELECT count(*) FROM devices`) != 1 {
		t.Fatal("expected device")
	}
	if countRows(t, pool, `SELECT count(*) FROM audit_log WHERE action = 'register'`) != 1 {
		t.Fatal("expected register audit")
	}
}

func TestLoginLockout(t *testing.T) {
	service, _ := newTestService(t)
	phone := randomPhone()
	if _, err := service.Register(context.Background(), registerInput(phone)); err != nil {
		t.Fatalf("Register error = %v", err)
	}

	for attempt := 0; attempt < 5; attempt++ {
		_, err := service.Login(context.Background(), LoginInput{Phone: phone, Password: "wrong-pass"})
		requireDomain(t, err, "INVALID_CREDENTIALS", http.StatusUnauthorized)
	}
	_, err := service.Login(context.Background(), LoginInput{Phone: phone, Password: "wrong-pass"})
	requireDomain(t, err, "LOGIN_LOCKED", http.StatusTooManyRequests)
}

func TestRefreshReuseRevokesFamily(t *testing.T) {
	service, pool := newTestService(t)
	response, err := service.Register(context.Background(), registerInput(randomPhone()))
	if err != nil {
		t.Fatalf("Register error = %v", err)
	}

	rotated, err := service.Refresh(context.Background(), response.Tokens.RefreshToken)
	if err != nil {
		t.Fatalf("Refresh error = %v", err)
	}
	if rotated.RefreshToken == "" {
		t.Fatal("expected rotated refresh token")
	}

	_, err = service.Refresh(context.Background(), response.Tokens.RefreshToken)
	requireDomain(t, err, "REFRESH_REUSE_DETECTED", http.StatusUnauthorized)

	var familyID uuid.UUID
	if err := pool.QueryRow(context.Background(), `SELECT family_id FROM refresh_tokens LIMIT 1`).Scan(&familyID); err != nil {
		t.Fatalf("read family: %v", err)
	}
	active := countRows(t, pool, `SELECT count(*) FROM refresh_tokens WHERE family_id = $1 AND revoked_at IS NULL`, familyID)
	if active != 0 {
		t.Fatalf("active refresh tokens = %d, want 0", active)
	}
}

func TestOTPResetPasswordAndChangePassword(t *testing.T) {
	service, _ := newTestService(t)
	phone := randomPhone()
	input := registerInput(phone)
	if _, err := service.Register(context.Background(), input); err != nil {
		t.Fatalf("Register error = %v", err)
	}

	code, err := service.RequestOTP(context.Background(), phone, "reset")
	if err != nil {
		t.Fatalf("RequestOTP error = %v", err)
	}
	if err := service.ResetPassword(context.Background(), phone, code, "new-str0ng-pass"); err != nil {
		t.Fatalf("ResetPassword error = %v", err)
	}
	login, err := service.Login(context.Background(), LoginInput{Phone: phone, Password: "new-str0ng-pass"})
	if err != nil {
		t.Fatalf("Login after reset error = %v", err)
	}
	principal, err := service.tokens.ParseAccess(login.Tokens.AccessToken)
	if err != nil {
		t.Fatalf("ParseAccess error = %v", err)
	}
	if err := service.ChangePassword(context.Background(), principal.UserID, "new-str0ng-pass", "final-str0ng-pass"); err != nil {
		t.Fatalf("ChangePassword error = %v", err)
	}
	if _, err := service.Login(context.Background(), LoginInput{Phone: phone, Password: "final-str0ng-pass"}); err != nil {
		t.Fatalf("Login after change error = %v", err)
	}
}

func TestCrossTenantMemberAddReturnsNotFound(t *testing.T) {
	gin.SetMode(gin.TestMode)
	service, _ := newTestService(t)
	first, err := service.Register(context.Background(), registerInput(randomPhone()))
	if err != nil {
		t.Fatalf("Register first error = %v", err)
	}
	second, err := service.Register(context.Background(), registerInput(randomPhone()))
	if err != nil {
		t.Fatalf("Register second error = %v", err)
	}

	router := gin.New()
	router.Use(middleware.RequestID())
	RegisterRoutes(router, service)

	body, err := json.Marshal(addMemberRequest{Phone: first.User.Phone, Role: "cashier"})
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}
	request := httptest.NewRequest(http.MethodPost, "/v1/businesses/"+second.BusinessID.String()+"/members", strings.NewReader(string(body)))
	request.Header.Set("Authorization", "Bearer "+first.Tokens.AccessToken)
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404; body = %s", recorder.Code, recorder.Body.String())
	}
}

func TestAuditLogIsAppendOnly(t *testing.T) {
	service, pool := newTestService(t)
	if _, err := service.Register(context.Background(), registerInput(randomPhone())); err != nil {
		t.Fatalf("Register error = %v", err)
	}
	var auditID uuid.UUID
	if err := pool.QueryRow(context.Background(), `SELECT id FROM audit_log LIMIT 1`).Scan(&auditID); err != nil {
		t.Fatalf("read audit id: %v", err)
	}
	if _, err := pool.Exec(context.Background(), `UPDATE audit_log SET action = 'changed' WHERE id = $1`, auditID); err == nil {
		t.Fatal("expected audit update to fail")
	}
}
