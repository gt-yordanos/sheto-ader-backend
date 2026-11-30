package idempotency

import (
	"bytes"
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	platformerrors "github.com/shetoader/backend/internal/platform/errors"
	"github.com/shetoader/backend/internal/platform/middleware"
)

type ScopeFunc func(c *gin.Context) (uuid.UUID, bool)

type responseCapture struct {
	gin.ResponseWriter
	status int
	body   bytes.Buffer
}

func (w *responseCapture) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

func (w *responseCapture) Write(data []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	w.body.Write(data)
	return w.ResponseWriter.Write(data)
}

func (w *responseCapture) WriteString(data string) (int, error) {
	return w.Write([]byte(data))
}

func (w *responseCapture) finalStatus() int {
	if w.status == 0 {
		return http.StatusOK
	}
	return w.status
}

func Middleware(store *Store, scope ScopeFunc, skipPaths ...string) gin.HandlerFunc {
	return func(c *gin.Context) {
		if store == nil || !writeMethod(c.Request.Method) || skipPath(c.FullPath(), skipPaths) {
			c.Next()
			return
		}
		key := strings.TrimSpace(c.GetHeader("Idempotency-Key"))
		if key == "" {
			c.Next()
			return
		}
		scopeID, ok := scope(c)
		if !ok {
			scopeID = uuid.Nil
		}

		body, err := io.ReadAll(c.Request.Body)
		if err != nil {
			platformerrors.Internal(c.Writer, middleware.GetRequestID(c))
			c.Abort()
			return
		}
		c.Request.Body = io.NopCloser(bytes.NewReader(body))
		requestHash, err := HashRequest(body)
		if err != nil {
			platformerrors.Internal(c.Writer, middleware.GetRequestID(c))
			c.Abort()
			return
		}

		endpoint := c.FullPath()
		if endpoint == "" {
			endpoint = c.Request.URL.Path
		}
		dbKey := endpoint + ":" + key
		claim, err := store.Claim(c.Request.Context(), scopeID, dbKey, endpoint, requestHash)
		if err != nil {
			platformerrors.Internal(c.Writer, middleware.GetRequestID(c))
			c.Abort()
			return
		}
		switch claim.State {
		case StateClaimed:
		case StateDone:
			c.Header("Content-Type", "application/json")
			c.Header("Idempotent-Replayed", "true")
			c.Status(claim.Status)
			if len(claim.Body) > 0 {
				_, _ = c.Writer.Write(claim.Body)
			}
			c.Abort()
			return
		case StateMismatch:
			platformerrors.Write(c.Writer, http.StatusUnprocessableEntity, "IDEMPOTENCY_MISMATCH", "Idempotency key was used with a different request", nil, middleware.GetRequestID(c))
			c.Abort()
			return
		case StateInProgress:
			c.Header("Retry-After", "1")
			platformerrors.Write(c.Writer, http.StatusConflict, "IDEMPOTENCY_IN_PROGRESS", "Request with this idempotency key is already in progress", nil, middleware.GetRequestID(c))
			c.Abort()
			return
		}

		capture := &responseCapture{ResponseWriter: c.Writer}
		c.Writer = capture
		c.Next()

		status := capture.finalStatus()
		if status >= http.StatusOK && status < http.StatusInternalServerError {
			err = store.Complete(c.Request.Context(), scopeID, dbKey, status, capture.body.Bytes())
		} else {
			err = store.Delete(c.Request.Context(), scopeID, dbKey)
		}
		if err != nil {
			platformerrors.Internal(c.Writer, middleware.GetRequestID(c))
		}
	}
}

func skipPath(path string, skipPaths []string) bool {
	for _, skip := range skipPaths {
		if path == skip {
			return true
		}
	}
	return false
}

func writeMethod(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}
