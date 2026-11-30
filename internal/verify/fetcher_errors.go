package verify

import (
	"context"
	"errors"
)

func SanitizeError(err error) string {
	switch {
	case errors.Is(err, ErrVariantDisabled):
		return "variant_disabled"
	case errors.Is(err, ErrSSRF):
		return "target_not_allowed"
	case errors.Is(err, ErrRedirect):
		return "redirect_refused"
	case errors.Is(err, ErrBodyTooLarge):
		return "body_too_large"
	case errors.Is(err, ErrContentType):
		return "content_type_invalid"
	case errors.Is(err, ErrInvalidParam):
		return "invalid_param"
	case errors.Is(err, ErrSecretNotFound):
		return "secret_missing"
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, ErrBankUnreachable):
		return "bank_unreachable"
	default:
		return "fetch_failed"
	}
}
