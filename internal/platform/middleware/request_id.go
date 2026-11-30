package middleware

import (
	"crypto/rand"
	"encoding/hex"

	"github.com/gin-gonic/gin"
)

type contextKey string

const RequestIDKey contextKey = "request_id"

const RequestIDHeader = "X-Request-ID"

func RequestID() gin.HandlerFunc {
	return func(c *gin.Context) {
		requestID := c.GetHeader(RequestIDHeader)
		if requestID == "" {
			buf := make([]byte, 16)
			if _, err := rand.Read(buf); err == nil {
				requestID = hex.EncodeToString(buf)
			} else {
				requestID = "req-" + c.Request.Method + "-" + c.Request.URL.Path
			}
		}
		if len(requestID) > 128 {
			requestID = requestID[:128]
		}

		c.Set(string(RequestIDKey), requestID)
		c.Header(RequestIDHeader, requestID)
		c.Next()
	}
}

func GetRequestID(c *gin.Context) string {
	value, ok := c.Get(string(RequestIDKey))
	if !ok {
		return ""
	}
	requestID, ok := value.(string)
	if !ok {
		return ""
	}
	return requestID
}
