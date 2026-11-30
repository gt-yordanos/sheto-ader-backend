package verify

import (
	"regexp"
	"strings"

	"github.com/shetoader/backend/internal/verify/hooks"
)

func findRef(variant VariantInfo, tokens []string, hookResults []hooks.Result, source string) (string, int, bool) {
	for _, hook := range hookResults {
		if hook.Provider == "" || hook.Provider == variant.Provider {
			if hook.Variant == "" || hook.Variant == variant.Variant {
				if variant.Variant == "cbe.current" && isCBEFTRef(hook.Ref) {
					continue
				}
				return hook.Ref, hook.Score + 30, true
			}
		}
	}
	if ref := regexRef(variant, tokens, source); ref != "" {
		if variant.Variant == "cbe.current" && isCBEFTRef(ref) {
			return "", 0, false
		}
		return ref, 10, false
	}
	return "", 0, false
}

func regexRef(variant VariantInfo, tokens []string, source string) string {
	compiled, err := regexp.Compile(variant.Config.Detect.RefRegex)
	if err != nil || compiled == nil {
		return ""
	}
	for _, token := range tokens {
		if matches := compiled.FindStringSubmatch(token); len(matches) > 0 {
			return matches[0]
		}
	}
	if source == "ocr" {
		for _, token := range tokens {
			fixed := fixDigits(token)
			if fixed != token {
				if matches := compiled.FindStringSubmatch(fixed); len(matches) > 0 {
					return matches[0]
				}
			}
		}
	}
	return ""
}

func fixDigits(token string) string {
	if !digitFixupPattern.MatchString(token) {
		return token
	}
	return digitFixupReplacer.Replace(token)
}

func isCBEFTRef(ref string) bool {
	return cbeFTRefPattern.MatchString(strings.TrimSpace(ref))
}

var (
	digitFixupPattern  = regexp.MustCompile(`^[0-9OI]{4,}$`)
	digitFixupReplacer = strings.NewReplacer("O", "0", "I", "1")
	cbeFTRefPattern    = regexp.MustCompile(`(?i)^FT[A-Za-z0-9]{10}$`)
)
