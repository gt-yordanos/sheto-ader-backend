package admin

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"github.com/shetoader/backend/internal/platform/middleware"
)

func (h *Handler) dashboard(c *gin.Context) {
	var result struct {
		ActiveBusinesses    int64   `json:"active_businesses"`
		ExpiringBusinesses  int64   `json:"expiring_businesses"`
		ExpiredBusinesses   int64   `json:"expired_businesses"`
		Signups7Days        int64   `json:"signups_7_days"`
		Revenue30DaysSantim int64   `json:"revenue_30_days_santim"`
		Verification24Hours int64   `json:"verification_24_hours"`
		VerificationSuccess float64 `json:"verification_success_rate"`
		DegradedVariants    int64   `json:"degraded_variants"`
		OpenSecurityEvents  int64   `json:"open_security_events"`
	}
	err := h.svc.pool.QueryRow(c.Request.Context(), `
		SELECT
			(SELECT count(DISTINCT s.business_id) FROM subscriptions s JOIN businesses b ON b.id = s.business_id
			 WHERE b.status = 'active' AND s.ends_at > now()),
			(SELECT count(DISTINCT s.business_id) FROM subscriptions s JOIN businesses b ON b.id = s.business_id
			 WHERE b.status = 'active' AND s.ends_at > now() AND s.ends_at <= now() + interval '7 days'),
			(SELECT count(DISTINCT b.id) FROM businesses b
			 WHERE NOT EXISTS (SELECT 1 FROM subscriptions s WHERE s.business_id = b.id AND s.ends_at > now())),
			(SELECT count(*) FROM businesses WHERE created_at > now() - interval '7 days'),
			(SELECT COALESCE(sum(o.amount_santim), 0) FROM sub_payments p
			 JOIN sub_orders o ON o.id = p.order_id
			 WHERE p.status IN ('approved', 'auto_approved') AND p.created_at > now() - interval '30 days'),
			(SELECT count(*) FROM verifications WHERE created_at > now() - interval '24 hours'),
			(SELECT CASE WHEN count(*) = 0 THEN 0 ELSE
				round(100.0 * count(*) FILTER (WHERE outcome = 'verified') / count(*), 2) END
			 FROM verifications WHERE created_at > now() - interval '24 hours'),
			(SELECT count(*) FROM provider_health ph
			 WHERE ph.checked_at = (SELECT max(checked_at) FROM provider_health WHERE variant_code = ph.variant_code)
			 AND NOT ph.shape_ok),
			(SELECT count(*) FROM security_events WHERE at > now() - interval '24 hours')`).Scan(
		&result.ActiveBusinesses, &result.ExpiringBusinesses, &result.ExpiredBusinesses,
		&result.Signups7Days, &result.Revenue30DaysSantim, &result.Verification24Hours,
		&result.VerificationSuccess, &result.DegradedVariants, &result.OpenSecurityEvents,
	)
	if err != nil {
		writeAPIError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error", nil)
		return
	}
	c.JSON(http.StatusOK, result)
}

func (h *Handler) adminHealth(c *gin.Context) {
	var dbOK bool
	err := h.svc.pool.QueryRow(c.Request.Context(), `SELECT true`).Scan(&dbOK)
	if err != nil || !dbOK {
		writeAPIError(c, http.StatusServiceUnavailable, "ADMIN_UNHEALTHY", "Admin service unhealthy", nil)
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "ok", "request_id": middleware.GetRequestID(c)})
}
