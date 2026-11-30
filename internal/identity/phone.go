package identity

import (
	"errors"
	"regexp"
	"strings"
)

var normalizedPhonePattern = regexp.MustCompile(`^\+251[79][0-9]{8}$`)

func NormalizePhone(input string) (string, error) {
	digits := strings.Map(func(r rune) rune {
		switch r {
		case ' ', '-', '(', ')':
			return -1
		}
		return r
	}, strings.TrimSpace(input))

	switch {
	case strings.HasPrefix(digits, "+251"):
	case strings.HasPrefix(digits, "251"):
		digits = "+" + digits
	case strings.HasPrefix(digits, "09") || strings.HasPrefix(digits, "07"):
		digits = "+251" + digits[1:]
	case len(digits) == 9 && (digits[0] == '7' || digits[0] == '9'):
		digits = "+251" + digits
	default:
		return "", errors.New("invalid phone number")
	}

	if !normalizedPhonePattern.MatchString(digits) {
		return "", errors.New("invalid phone number")
	}
	return digits, nil
}
