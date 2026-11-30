package verify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var ErrParse = errors.New("receipt parse failed")

type ParseOptions struct {
	Ref string
}

func ParseResponse(ctx context.Context, response *FetchResult, variant *VariantInfo, opts ParseOptions) (Receipt, error) {
	if response == nil || variant == nil {
		return Receipt{}, ErrParse
	}
	receipt := baseReceipt(variant, response)
	if response.NotFound {
		return receipt, nil
	}
	var values map[string]string
	var err error
	switch variant.Config.Response.Kind {
	case "json":
		values, err = parseJSONFields(response.Body, variant.Config.Response.Map)
	case "html_labels":
		values, err = parseLabelFields(response.Body, variant.Config.Response.Map, true)
	case "pdf_labels":
		text, pdfErr := pdfToText(ctx, response.Body)
		if pdfErr != nil {
			return Receipt{}, ErrParse
		}
		values, err = parseLabelFields([]byte(text), variant.Config.Response.Map, false)
	default:
		return Receipt{}, ErrParse
	}
	if err != nil {
		return Receipt{}, err
	}
	if err := applyFields(&receipt, values, variant.Config, opts.Ref); err != nil {
		return Receipt{}, err
	}
	return receipt, nil
}

func baseReceipt(variant *VariantInfo, response *FetchResult) Receipt {
	return Receipt{
		Provider:           variant.Provider,
		Variant:            variant.Variant,
		Version:            variant.Version,
		Currency:           "",
		TimePrecision:      variant.Config.Time.Precision,
		NotFound:           response.NotFound,
		NotFoundConfidence: response.NotFoundConfidence,
	}
}

func parseJSONFields(body []byte, mapping map[string]string) (map[string]string, error) {
	var root any
	if err := json.Unmarshal(body, &root); err != nil {
		return nil, ErrParse
	}
	values := make(map[string]string, len(mapping))
	for field, path := range mapping {
		value, ok := jsonPath(root, path)
		if ok {
			values[field] = value
		}
	}
	return values, nil
}

func jsonPath(root any, path string) (string, bool) {
	if path == "" {
		return "", false
	}
	tokens := pathTokenPattern.FindAllString(strings.TrimPrefix(path, "$."), -1)
	if len(tokens) == 0 {
		return "", false
	}
	current := root
	for _, token := range tokens {
		switch value := current.(type) {
		case map[string]any:
			current, _ = value[token]
		case []any:
			index, err := strconv.Atoi(token)
			if err != nil || index < 0 || index >= len(value) {
				return "", false
			}
			current = value[index]
		default:
			return "", false
		}
	}
	if current == nil {
		return "", false
	}
	switch typed := current.(type) {
	case string:
		return typed, true
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64), true
	case bool:
		return strconv.FormatBool(typed), true
	default:
		return fmt.Sprint(typed), true
	}
}

var pathTokenPattern = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]*|[0-9]+`)
