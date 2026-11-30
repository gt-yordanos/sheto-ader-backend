package apierror

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	platformerrors "github.com/shetoader/backend/internal/platform/errors"
	"github.com/shetoader/backend/internal/platform/middleware"
)

type Error struct {
	Status  int
	Code    string
	Message string
	Details any
	Cause   error
}

func (e *Error) Error() string {
	if e.Cause != nil {
		return e.Cause.Error()
	}
	return e.Message
}

func New(status int, code string, message string, details any, cause error) *Error {
	return &Error{Status: status, Code: code, Message: message, Details: details, Cause: cause}
}

func NotFound(message string) *Error {
	return New(http.StatusNotFound, "NOT_FOUND", message, nil, nil)
}

func Validation(message string, details any) *Error {
	return New(http.StatusUnprocessableEntity, "VALIDATION_FAILED", message, details, nil)
}

func Forbidden(message string) *Error {
	return New(http.StatusForbidden, "FORBIDDEN", message, nil, nil)
}

func Write(c *gin.Context, err error) {
	requestID := middleware.GetRequestID(c)
	var domain *Error
	if errors.As(err, &domain) {
		platformerrors.Write(c.Writer, domain.Status, domain.Code, domain.Message, domain.Details, requestID)
		return
	}
	platformerrors.Internal(c.Writer, requestID)
}

func Internal(c *gin.Context) {
	platformerrors.Internal(c.Writer, middleware.GetRequestID(c))
}
