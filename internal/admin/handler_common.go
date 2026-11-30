package admin

import (
	"strconv"

	"github.com/gin-gonic/gin"
)

type Handler struct {
	svc *Service
}

func RegisterRoutes(router *gin.Engine, svc *Service, allowBootstrap bool) {
	h := &Handler{svc: svc}
	group := router.Group("/admin/v1")
	auth := svc.RequireAuth()

	if allowBootstrap {
		group.POST("/auth/bootstrap", h.bootstrap)
	}
	group.POST("/auth/login", h.login)
	group.POST("/auth/refresh", h.refresh)
	group.POST("/auth/logout", h.logout)
	group.POST("/auth/totp/start", h.totpStart)
	group.POST("/auth/totp/verify", h.totpVerify)
	group.POST("/auth/totp/login", h.totpLogin)

	secured := group.Group("")
	secured.Use(auth)
	secured.POST("/auth/step-up", h.stepUp)
	secured.GET("/auth/sessions", RequirePermission(PermOpsRead), h.sessions)
	secured.DELETE("/auth/sessions/:id", RequirePermission(PermOpsRead), h.revokeSession)
	secured.GET("/me", h.me)

	secured.GET("/dashboard", RequirePermission(PermDashboardRead), h.dashboard)
	secured.GET("/businesses", RequirePermission(PermBusinessRead), h.businesses)
	secured.GET("/businesses/:id", RequirePermission(PermBusinessRead), h.businessDetail)
	secured.POST("/businesses/:id/suspend", RequirePermission(PermBusinessWrite), svc.RequireStepUp(), h.suspendBusiness)
	secured.POST("/businesses/:id/activate", RequirePermission(PermBusinessWrite), h.activateBusiness)

	secured.GET("/subscriptions", RequirePermission(PermSubscriptionRead), h.subscriptions)
	secured.POST("/subscriptions/grant", RequirePermission(PermSubscriptionWrite), svc.RequireStepUp(), h.grantSubscription)

	secured.GET("/payments", RequirePermission(PermPaymentRead), h.payments)
	secured.POST("/payments/:id/approve", RequirePermission(PermPaymentWrite), h.approvePayment)
	secured.POST("/payments/:id/reject", RequirePermission(PermPaymentWrite), h.rejectPayment)

	secured.GET("/plans", RequirePermission(PermPriceRead), h.plans)
	secured.GET("/prices", RequirePermission(PermPriceRead), h.prices)
	secured.POST("/prices", RequirePermission(PermPriceWrite), svc.RequireStepUp(), h.createPrice)
	secured.GET("/prices/history", RequirePermission(PermPriceRead), h.priceHistory)

	secured.GET("/providers", RequirePermission(PermProviderRead), h.providers)
	secured.GET("/providers/code/:code/variants", RequirePermission(PermProviderRead), h.providerVariants)
	secured.GET("/providers/variants/:variant", RequirePermission(PermProviderRead), h.providerVariant)
	secured.GET("/providers/variants/:variant/fixtures", RequirePermission(PermProviderRead), h.providerFixtures)
	secured.POST("/providers/variants/:variant/fixtures", RequirePermission(PermProviderWrite), h.createProviderFixture)
	secured.POST("/providers/variants/:variant/test", RequirePermission(PermProviderRead), h.testProvider)
	secured.POST("/providers/variants/:variant/publish", RequirePermission(PermProviderWrite), svc.RequireStepUp(), h.publishVariant)
	secured.POST("/providers/variants/:variant/rollback", RequirePermission(PermProviderWrite), svc.RequireStepUp(), h.rollbackVariant)
	secured.POST("/providers/variants/:variant/kill-switch", RequirePermission(PermProviderWrite), h.killSwitch)

	secured.PUT("/secrets/:provider/:name", RequirePermission(PermSecretWrite), h.putSecret)
	secured.GET("/secrets", RequirePermission(PermSecretWrite), h.listSecretNames)

	secured.GET("/platform-accounts", RequirePermission(PermPriceRead), h.platformAccounts)
	secured.POST("/platform-accounts", RequirePermission(PermPriceWrite), h.createPlatformAccount)
	secured.PATCH("/platform-accounts/:id", RequirePermission(PermPriceWrite), h.updatePlatformAccount)
	secured.DELETE("/platform-accounts/:id", RequirePermission(PermPriceWrite), h.deletePlatformAccount)

	secured.GET("/security-events", RequirePermission(PermSecurityRead), h.securityEvents)
	secured.GET("/audit", RequirePermission(PermAuditRead), h.auditList)
	secured.GET("/ops/settings", RequirePermission(PermOpsRead), h.opsSettings)
	secured.PUT("/ops/settings/:key", RequirePermission(PermOpsWrite), h.putOpsSetting)
	secured.GET("/ops/admins", RequirePermission(PermOpsRead), h.adminList)
	secured.POST("/ops/admins", RequirePermission(PermOpsWrite), h.createAdminUser)
	secured.PATCH("/ops/admins/:id", RequirePermission(PermOpsWrite), h.updateAdminUser)
	secured.GET("/support/receipts", RequirePermission(PermSupportRead), h.receiptLookup)
	secured.GET("/health", h.adminHealth)
}

func intQuery(c *gin.Context, name string, fallback int) int {
	value := c.Query(name)
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil || parsed < 1 {
		return fallback
	}
	return parsed
}
