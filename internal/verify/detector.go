package verify

import (
	"context"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/shetoader/backend/internal/verify/hooks"
)

type ScanInput struct {
	Text   string            `json:"text"`
	Source string            `json:"source"`
	Hint   string            `json:"hint"`
	Extra  map[string]string `json:"extra"`
}

type DetectedMatch struct {
	Provider string
	Variant  string
	Version  int
	Egress   string
	Config   VariantConfig
	Ref      string
	OCRRef   string
	Params   map[string]string
	Score    int
}

type Detection struct {
	Matches    []DetectedMatch
	Ambiguous  bool
	NeedsInput []string
	Conflicts  bool
}

type Detector struct {
	hooks *hooks.Registry
}

func NewDetector(hookRegistry *hooks.Registry) *Detector {
	if hookRegistry == nil {
		hookRegistry = hooks.DefaultRegistry()
	}
	return &Detector{hooks: hookRegistry}
}

func (d *Detector) Detect(ctx context.Context, input ScanInput, snap *RegistrySnapshot) Detection {
	result := Detection{NeedsInput: []string{}}
	if snap == nil {
		result.NeedsInput = append(result.NeedsInput, "provider")
		return result
	}
	text := normalizeText(input.Text)
	tokens := strings.Fields(text)
	urls := extractURLs(text)
	hookResults := d.hooks.Decode(ctx, input.Text)
	candidates := make(map[string]*DetectedMatch)
	for _, code := range snap.Order {
		variant := snap.Variants[code]
		if !variant.Enabled || !hintAllows(input.Hint, variant) {
			continue
		}
		match := matchVariant(variant, tokens, urls, hookResults, input)
		if match == nil {
			continue
		}
		candidates[code] = match
	}
	refs := make(map[string]bool)
	for _, match := range candidates {
		refs[match.Ref] = true
	}
	if len(refs) > 1 {
		result.Conflicts = true
	}
	codes := make([]string, 0, len(candidates))
	for code := range candidates {
		codes = append(codes, code)
	}
	sort.Slice(codes, func(i, j int) bool {
		left, right := candidates[codes[i]], candidates[codes[j]]
		if left.Score != right.Score {
			return left.Score > right.Score
		}
		return codes[i] < codes[j]
	})
	providers := make(map[string]bool)
	needs := make(map[string]bool)
	for _, code := range codes {
		match := candidates[code]
		if match.OCRRef != "" && match.OCRRef != match.Ref {
			result.Conflicts = true
		}
		providers[match.Provider] = true
		if missing, ok := match.Params["__missing"]; ok {
			for _, name := range strings.Split(missing, ",") {
				if name != "" {
					needs[name] = true
				}
			}
			delete(match.Params, "__missing")
		}
		if len(result.Matches) < 3 {
			result.Matches = append(result.Matches, *match)
		}
	}
	for name := range needs {
		result.NeedsInput = append(result.NeedsInput, name)
	}
	sort.Strings(result.NeedsInput)
	result.Ambiguous = len(providers) > 1
	return result
}

func matchVariant(variant VariantInfo, tokens []string, urls []*url.URL, hookResults []hooks.Result, input ScanInput) *DetectedMatch {
	ref, score, fromHook := findRef(variant, tokens, hookResults, input.Source)
	ocrRef := regexRef(variant, tokens, input.Source)
	var matchedURL *url.URL
	for _, parsed := range urls {
		if hostMatchesVariant(parsed.Host, variant) {
			matchedURL = parsed
			score += 20
			break
		}
	}
	if ref == "" && matchedURL == nil {
		return nil
	}
	params := extractParams(variant, matchedURL, tokens, input.Extra)
	if ref == "" && matchedURL != nil {
		segments := strings.Split(strings.Trim(matchedURL.EscapedPath(), "/"), "/")
		if len(segments) > 0 {
			ref = segments[len(segments)-1]
		}
	}
	if !refValuePattern.MatchString(ref) {
		return nil
	}
	if variant.Variant == "cbe.current" && isCBEFTRef(ref) {
		return nil
	}
	params["ref"] = ref
	for _, hook := range hookResults {
		for key, value := range hook.Params {
			if _, ok := params[key]; !ok && refValuePattern.MatchString(value) {
				params[key] = value
			}
		}
	}
	missing := []string{}
	for _, spec := range variant.Config.Inputs {
		if _, ok := params[spec.Name]; !ok {
			if spec.Required {
				missing = append(missing, spec.Name)
			}
			params[spec.Name] = ""
		}
	}
	if len(missing) > 0 {
		params["__missing"] = strings.Join(missing, ",")
	}
	if !fromHook && input.Source == "ocr" && !variant.Config.OCRViable {
		return nil
	}
	if !fromHook || ocrRef == ref {
		ocrRef = ""
	}
	return &DetectedMatch{
		Provider: variant.Provider, Variant: variant.Variant, Version: variant.Version,
		Egress: variant.Egress, Config: variant.Config, Ref: ref, OCRRef: ocrRef,
		Params: params, Score: score,
	}
}

func normalizeText(value string) string {
	value = strings.ReplaceAll(value, "\r\n", "\n")
	value = strings.ReplaceAll(value, "\r", "\n")
	return strings.TrimSpace(value)
}

func extractURLs(text string) []*url.URL {
	matches := urlPattern.FindAllString(text, -1)
	result := make([]*url.URL, 0, len(matches))
	for _, raw := range matches {
		trimmed := strings.TrimRight(raw, ".,;)]}")
		parsed, err := url.Parse(trimmed)
		if err == nil && parsed.Host != "" {
			result = append(result, parsed)
		}
	}
	return result
}

func hostMatchesVariant(hostport string, variant VariantInfo) bool {
	for _, host := range variant.Config.Detect.Hosts {
		if hostPatternMatches(host, hostport) {
			return true
		}
	}
	return false
}

func hintAllows(hint string, variant VariantInfo) bool {
	hint = strings.ToLower(strings.TrimSpace(hint))
	if hint == "" {
		return true
	}
	return hint == strings.ToLower(variant.Provider) || hint == strings.ToLower(variant.Variant)
}

func extractParams(variant VariantInfo, matchedURL *url.URL, tokens []string, extra map[string]string) map[string]string {
	params := make(map[string]string, len(variant.Config.Inputs)+2)
	for key, value := range extra {
		if refValuePattern.MatchString(value) {
			params[key] = value
		}
	}
	for _, spec := range variant.Config.Inputs {
		if value, ok := inputValue(spec.From, matchedURL, tokens); ok {
			params[spec.Name] = value
		}
	}
	return params
}

func inputValue(from string, matchedURL *url.URL, tokens []string) (string, bool) {
	if matchedURL != nil {
		if strings.HasPrefix(from, "url.path[") {
			index := inputIndexPattern.FindStringSubmatch(from)
			if len(index) == 2 {
				parts := strings.Split(strings.Trim(matchedURL.EscapedPath(), "/"), "/")
				position, _ := strconv.Atoi(index[1])
				if position < len(parts) {
					return parts[position], true
				}
			}
		}
		if strings.HasPrefix(from, "url.query[") {
			name := strings.TrimSuffix(strings.TrimPrefix(from, "url.query["), "]")
			return matchedURL.Query().Get(name), matchedURL.Query().Has(name)
		}
	}
	if strings.HasPrefix(from, "text.token[") || strings.HasPrefix(from, "text.line[") {
		index := inputIndexPattern.FindStringSubmatch(from)
		if len(index) == 2 {
			position, _ := strconv.Atoi(index[1])
			if position < len(tokens) {
				return tokens[position], true
			}
		}
	}
	if from == "text" && len(tokens) > 0 {
		return tokens[0], true
	}
	return "", false
}

var (
	urlPattern        = regexp.MustCompile(`https?://[^\s<>"']+`)
	inputIndexPattern = regexp.MustCompile(`\[([0-9]{1,3})\]`)
	refValuePattern   = regexp.MustCompile(`^[A-Za-z0-9._:/?=&%#@+-]{1,256}$`)
)
