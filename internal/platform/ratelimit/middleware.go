package ratelimit

import (
	"math"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	platformerrors "github.com/shetoader/backend/internal/platform/errors"
	"github.com/shetoader/backend/internal/platform/middleware"
)

type KeyFunc func(c *gin.Context) string

func Middleware(limiter Limiter, key KeyFunc) gin.HandlerFunc {
	return func(c *gin.Context) {
		if limiter == nil || exempt(c.Request.URL.Path) {
			c.Next()
			return
		}
		keyValue := key(c)
		if keyValue == "" {
			c.Next()
			return
		}
		allowed, retryAfter := limiter.Allow(keyValue)
		if allowed {
			c.Next()
			return
		}
		seconds := int(math.Ceil(retryAfter.Seconds()))
		if seconds < 1 {
			seconds = 1
		}
		c.Header("Retry-After", strconv.Itoa(seconds))
		platformerrors.Write(c.Writer, http.StatusTooManyRequests, "RATE_LIMITED", "Too many requests", nil, middleware.GetRequestID(c))
		c.Abort()
	}
}

func exempt(path string) bool {
	return path == "/healthz" || path == "/readyz"
}
