package verify

import (
	"bytes"
	"context"
	"html"
	"io"
	"os/exec"
	"regexp"
	"strings"
)

func parseLabelFields(body []byte, mapping map[string]string, stripHTML bool) (map[string]string, error) {
	text := string(body)
	if stripHTML {
		text = html.UnescapeString(text)
		text = blockTagPattern.ReplaceAllString(text, "\n")
		text = tagPattern.ReplaceAllString(text, "")
		text = html.UnescapeString(text)
	}
	labels := make(map[string]string)
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || len(line) > 512 {
			continue
		}
		index := strings.IndexAny(line, ":=")
		if index <= 0 {
			continue
		}
		label := normalizeLabel(line[:index])
		value := strings.TrimSpace(line[index+1:])
		if label != "" && value != "" {
			labels[label] = safeText(value, 256)
		}
	}
	values := make(map[string]string, len(mapping))
	for field, label := range mapping {
		if value, ok := labels[normalizeLabel(label)]; ok {
			values[field] = value
		}
	}
	return values, nil
}

func normalizeLabel(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	return spacesPattern.ReplaceAllString(value, " ")
}

func pdfToText(ctx context.Context, body []byte) (string, error) {
	cmd := exec.CommandContext(ctx, "pdftotext", "-layout", "-", "-")
	cmd.Stdin = bytes.NewReader(body)
	var out limitedBuffer
	cmd.Stdout = &out
	cmd.Stderr = io.Discard
	if err := cmd.Run(); err != nil {
		return "", err
	}
	return out.String(), nil
}

type limitedBuffer struct {
	bytes.Buffer
}

func (b *limitedBuffer) Write(data []byte) (int, error) {
	if b.Len()+len(data) > 1<<20 {
		return 0, ErrBodyTooLarge
	}
	return b.Buffer.Write(data)
}

func applyFields(receipt *Receipt, values map[string]string, cfg VariantConfig, inputRef string) error {
	ref := cleanField(values["reference"])
	if ref == "" {
		ref = cleanField(inputRef)
	}
	receipt.CanonicalRef = safeText(ref, 128)
	if receipt.CanonicalRef == "" {
		return ErrParse
	}
	if amount, ok := parseAmount(values["amount"]); ok {
		receipt.AmountSantim = amount
	} else {
		return ErrParse
	}
	receipt.Currency = safeText(cleanField(values["currency"]), 8)
	receipt.PayerName = safeText(cleanField(values["payer"]), 128)
	receipt.PayerAcctMasked = maskAccount(values["payer_acct"], cfg.MaskRule)
	receipt.ReceiverName = safeText(cleanField(values["receiver"]), 128)
	receipt.ReceiverAcctMasked = maskAccount(values["receiver_acct"], cfg.MaskRule)
	if parsed, precision, ok := parseReceiptTime(values["time"], cfg); ok {
		receipt.ReceiptTime = parsed
		if precision != "" {
			receipt.TimePrecision = precision
		}
	} else {
		return ErrParse
	}
	receipt.TransactionType = safeText(cleanField(values["transaction_type"]), 64)
	if fee, ok := parseAmount(values["fee"]); ok {
		receipt.FeeSantim = fee
	}
	if total, ok := parseAmount(values["total_paid"]); ok {
		receipt.TotalPaidSantim = total
	}
	receipt.Reason = "receipt_parsed"
	return nil
}

func cleanField(value string) string {
	return strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return -1
		}
		return r
	}, strings.TrimSpace(value))
}

var (
	tagPattern      = regexp.MustCompile(`<[^>]+>`)
	blockTagPattern = regexp.MustCompile(`(?i)</?(br|p|div|tr|li|h[1-6]|td)[^>]*>`)
	spacesPattern   = regexp.MustCompile(`\s+`)
)
