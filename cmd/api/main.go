package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/shetoader/backend/internal/admin"
	"github.com/shetoader/backend/internal/closing"
	"github.com/shetoader/backend/internal/credit"
	"github.com/shetoader/backend/internal/customers"
	"github.com/shetoader/backend/internal/identity"
	"github.com/shetoader/backend/internal/money"
	"github.com/shetoader/backend/internal/platform/config"
	platformdb "github.com/shetoader/backend/internal/platform/db"
	"github.com/shetoader/backend/internal/platform/entitlement"
	platformerrors "github.com/shetoader/backend/internal/platform/errors"
	"github.com/shetoader/backend/internal/platform/idempotency"
	"github.com/shetoader/backend/internal/platform/logger"
	"github.com/shetoader/backend/internal/platform/middleware"
	"github.com/shetoader/backend/internal/platform/ratelimit"
	"github.com/shetoader/backend/internal/sales"
	"github.com/shetoader/backend/internal/subscription"
	syncx "github.com/shetoader/backend/internal/sync"
	"github.com/shetoader/backend/internal/verify"
)

type healthResponse struct {
	Status  string `json:"status"`
	Version string `json:"version"`
	Time    string `json:"time"`
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	if cfg.AppEnv == "production" {
		gin.SetMode(gin.ReleaseMode)
	}

	log := logger.New(cfg.AppEnv, cfg.AppVersion, cfg.LogLevel)
	pool, err := platformdb.New(ctx, cfg)
	if err != nil {
		log.Error("database_connect_failed", "error", err)
		os.Exit(1)
	}
	defer pool.Close()

	identitySvc, err := identity.NewService(pool, identity.ServiceConfig{
		AccessTTL:  time.Duration(cfg.AccessTokenTTLSeconds) * time.Second,
		RefreshTTL: time.Duration(cfg.RefreshTokenTTLSeconds) * time.Second,
		ReuseGrace: time.Duration(cfg.RefreshReuseGraceSeconds) * time.Second,
		TrialDays:  cfg.TrialDays,
	}, cfg.JWTPrivateKey, cfg.JWTPublicKey, identity.LogSMSSender{})
	if err != nil {
		log.Error("identity_init_failed", "error", err)
		os.Exit(1)
	}
	identitySvc.SetEntitlementProvider(func(ctx context.Context, businessID uuid.UUID) (entitlement.Info, error) {
		return entitlement.Get(ctx, pool, businessID)
	})

	adminSvc, err := admin.NewService(pool, cfg.JWTPrivateKey, cfg.JWTPublicKey, admin.Config{
		AccessTTL:      15 * time.Minute,
		RefreshTTL:     12 * time.Hour,
		ChallengeTTL:   5 * time.Minute,
		StepUpTTL:      5 * time.Minute,
		EncryptionKey:  cfg.DataEncryptionKey,
		AllowBootstrap: cfg.AppEnv != "production",
	})
	if err != nil {
		log.Error("admin_init_failed", "error", err)
		os.Exit(1)
	}

	verifySvc, err := verify.NewService(pool, verify.ConfigFromPlatform(cfg))
	if err != nil {
		log.Error("verification_init_failed", "error", err)
		os.Exit(1)
	}
	if err := verifySvc.Start(ctx); err != nil {
		log.Error("verification_registry_start_failed", "error", err)
		os.Exit(1)
	}

	router := newRouter(cfg, log, pool, identitySvc, verifySvc, adminSvc)
	server := &http.Server{
		Addr:              fmt.Sprintf("0.0.0.0:%d", cfg.HTTPPort),
		Handler:           router,
		ReadTimeout:       cfg.ReadTimeout,
		WriteTimeout:      cfg.WriteTimeout,
		IdleTimeout:       cfg.IdleTimeout,
		ReadHeaderTimeout: cfg.ReadTimeout,
	}

	metricsMux := http.NewServeMux()
	metricsMux.Handle("/metrics", promhttp.Handler())
	metricsServer := &http.Server{
		Addr:              fmt.Sprintf("0.0.0.0:%d", cfg.MetricsPort),
		Handler:           metricsMux,
		ReadHeaderTimeout: cfg.ReadTimeout,
	}

	errCh := make(chan error, 2)
	go func() {
		log.Info("api_listening", "port", cfg.HTTPPort)
		errCh <- server.ListenAndServe()
	}()
	go func() {
		log.Info("metrics_listening", "port", cfg.MetricsPort)
		errCh <- metricsServer.ListenAndServe()
	}()

	select {
	case <-ctx.Done():
	case serveErr := <-errCh:
		if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			log.Error("server_failed", "error", serveErr)
			stop()
		}
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()

	if err := server.Shutdown(shutdownCtx); err != nil {
		log.Error("api_shutdown_failed", "error", err)
	}
	if err := metricsServer.Shutdown(shutdownCtx); err != nil {
		log.Error("metrics_shutdown_failed", "error", err)
	}
	log.Info("api_stopped")
}

func newRouter(cfg config.Config, log *slog.Logger, pool *pgxpool.Pool, identitySvc *identity.Service, verifySvc *verify.Service, adminSvc *admin.Service) *gin.Engine {
	router := gin.New()

	var idemStore *idempotency.Store
	if pool != nil {
		idemStore = idempotency.NewStore(pool)
	}
	limiter := ratelimit.NewInMemory(cfg.RateLimitRequests, cfg.RateLimitWindow)
	entitlements := entitlement.NewCached(30 * time.Second)
	router.Use(
		middleware.RequestID(),
		middleware.Logger(log),
		middleware.BodyLimit(1<<20),
		middleware.Recovery(log),
		ratelimit.Middleware(limiter, func(c *gin.Context) string {
			if principal, ok := identity.CurrentPrincipal(c); ok {
				return "user:" + principal.UserID.String()
			}
			if _, key := authorizationScope(c); key != "" {
				return key
			}
			return "ip:" + c.ClientIP()
		}),
		idempotency.Middleware(idemStore, func(c *gin.Context) (uuid.UUID, bool) {
			if principal, ok := identity.CurrentPrincipal(c); ok {
				return principal.UserID, true
			}
			scope, key := authorizationScope(c)
			return scope, key != ""
		}, "/v1/sales",
		),
	)

	router.GET("/healthz", func(c *gin.Context) {
		c.JSON(http.StatusOK, healthResponse{
			Status:  "ok",
			Version: cfg.AppVersion,
			Time:    time.Now().UTC().Format(time.RFC3339Nano),
		})
	})

	router.GET("/readyz", func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 3*time.Second)
		defer cancel()

		if err := platformdb.Ping(ctx, pool); err != nil {
			log.Error("readiness_failed",
				"error", err,
				"request_id", middleware.GetRequestID(c),
			)
			platformerrors.Write(c.Writer, http.StatusServiceUnavailable, "NOT_READY", "Service not ready", nil, middleware.GetRequestID(c))
			return
		}

		c.JSON(http.StatusOK, healthResponse{
			Status:  "ready",
			Version: cfg.AppVersion,
			Time:    time.Now().UTC().Format(time.RFC3339Nano),
		})
	})

	var writeGuard gin.HandlerFunc
	if pool != nil {
		writeGuard = tenantWriteGuard(pool, entitlements)
	}
	if writeGuard != nil {
		identity.RegisterRoutes(router, identitySvc, writeGuard)
	} else {
		identity.RegisterRoutes(router, identitySvc)
	}
	if pool != nil && adminSvc != nil {
		admin.RegisterRoutes(router, adminSvc, cfg.AppEnv != "production")
	}
	if pool != nil && identitySvc != nil {
		requireAuth := identitySvc.RequireAuth()
		writeAuth := requireAuth
		if writeGuard != nil {
			writeAuth = func(c *gin.Context) {
				requireAuth(c)
				if c.IsAborted() {
					return
				}
				writeGuard(c)
			}
		}
		requirePermission := identitySvc.RequirePermission
		money.RegisterRoutes(router, money.NewService(pool), writeAuth)
		customers.RegisterRoutes(router, customers.NewService(pool), writeAuth)
		sales.RegisterRoutes(router, sales.NewServiceWithConfig(pool, cfg.LateEntryMaxDays), writeAuth)
		closing.RegisterRoutes(router, closing.NewService(pool), writeAuth)
		syncx.RegisterRoutes(router, syncx.NewService(pool), writeAuth)
		credit.RegisterRoutes(router, credit.NewService(pool), writeAuth, requirePermission)
		subscription.RegisterRoutes(router, subscription.NewService(pool), requireAuth, requirePermission)
		if verifySvc != nil {
			verify.RegisterRoutes(router, verifySvc, writeAuth, requirePermission(identity.PermissionVerifyOverride))
		}
	}

	return router
}

func tenantWriteGuard(pool *pgxpool.Pool, entitlements *entitlement.Cached) gin.HandlerFunc {
	return func(c *gin.Context) {
		switch c.Request.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			c.Next()
			return
		}
		principal, ok := identity.CurrentPrincipal(c)
		if !ok {
			c.Next()
			return
		}
		info, err := entitlements.Get(c.Request.Context(), pool, principal.BusinessID)
		if err != nil {
			platformerrors.Internal(c.Writer, middleware.GetRequestID(c))
			c.Abort()
			return
		}
		if !info.IsWritable() {
			platformerrors.Write(c.Writer, http.StatusForbidden, "SUBSCRIPTION_READ_ONLY", "Subscription is read-only", nil, middleware.GetRequestID(c))
			c.Abort()
			return
		}
		c.Next()
	}
}

func authorizationScope(c *gin.Context) (uuid.UUID, string) {
	authorization := c.GetHeader("Authorization")
	if authorization == "" {
		return uuid.Nil, ""
	}
	sum := sha256.Sum256([]byte(authorization))
	var scope uuid.UUID
	copy(scope[:], sum[:16])
	scope[6] = (scope[6] & 0x0f) | 0x40
	scope[8] = (scope[8] & 0x3f) | 0x80
	return scope, "token:" + scope.String()
}
