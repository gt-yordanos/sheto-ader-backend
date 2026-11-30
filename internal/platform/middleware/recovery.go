package middleware

import (
	"log/slog"
	"runtime/debug"

	"github.com/gin-gonic/gin"

	platformerrors "github.com/shetoader/backend/internal/platform/errors"
)

func Recovery(logger *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if recovered := recover(); recovered != nil {
				logger.Error("panic_recovered",
					"panic", recovered,
					"stack", string(debug.Stack()),
					"request_id", GetRequestID(c),
				)
				if !c.Writer.Written() {
					platformerrors.Internal(c.Writer, GetRequestID(c))
				}
				c.Abort()
			}
		}()

		c.Next()
	}
}
