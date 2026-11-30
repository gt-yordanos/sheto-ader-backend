package verify

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

type SavedAccount struct {
	Provider   string
	HolderName string
	AcctLast4  string
	Phone      string
	Kind       string
}

type MatcherInput struct {
	Receipt              Receipt
	Variant              *VariantInfo
	Saved                []SavedAccount
	Now                  time.Time
	Context              string
	FreshnessMinutes     int
	RepaymentWindowHours int
	ExpectedAmountSantim int64
	Claim                ClaimOwner
}

type MatchOutcome struct {
	Outcome       string
	PrimaryReason string
	ReceiverMatch string
	Checks        map[string]any
}

type rankedOutcome struct {
	outcome  string
	reason   string
	priority int
}

func MatchReceipt(input MatcherInput) MatchOutcome {
	checks := map[string]any{}
	receipt := input.Receipt
	if receipt.NotFound {
		reason := "receipt_not_found"
		if receipt.NotFoundConfidence == "inconclusive" {
			reason = "receipt_not_confirmed"
		}
		return MatchOutcome{Outcome: "not_found", PrimaryReason: reason, ReceiverMatch: "n/a", Checks: checks}
	}
	if len(receipt.NeedsInput) > 0 {
		return MatchOutcome{Outcome: "needs_input", PrimaryReason: "input_required", ReceiverMatch: "n/a", Checks: checks}
	}
	receiver, receiverChecks := matchReceiver(receipt, input.Saved, maskRuleFor(input.Variant))
	checks["receiver"] = receiverChecks
	checks["receiver_match"] = receiver
	candidates := []rankedOutcome{}
	if receiver == "none" {
		candidates = append(candidates, rankedOutcome{"receiver_mismatch", "receiver_mismatch", 0})
	}
	if input.Claim.Exists {
		candidates = append(candidates, rankedOutcome{"duplicate", "duplicate", 1})
		checks["claim_same_business"] = input.Claim.SameBusiness
	}
	if !isFresh(input) {
		candidates = append(candidates, rankedOutcome{"stale", "stale", 2})
	}
	if input.ExpectedAmountSantim > 0 {
		checks["amount_checked"] = true
		if receipt.AmountSantim < input.ExpectedAmountSantim {
			candidates = append(candidates, rankedOutcome{"amount_short", "amount_short", 3})
		} else if receipt.AmountSantim > input.ExpectedAmountSantim {
			candidates = append(candidates, rankedOutcome{"amount_mismatch", "amount_mismatch", 4})
		}
	}
	if receiver == "weak" {
		candidates = append(candidates, rankedOutcome{"receiver_weak", "receiver_weak", 5})
	}
	if len(candidates) == 0 {
		return MatchOutcome{Outcome: "verified", PrimaryReason: "", ReceiverMatch: receiver, Checks: checks}
	}
	best := candidates[0]
	for _, candidate := range candidates[1:] {
		if candidate.priority < best.priority {
			best = candidate
		}
	}
	return MatchOutcome{Outcome: best.outcome, PrimaryReason: best.reason, ReceiverMatch: receiver, Checks: checks}
}

func maskRuleFor(variant *VariantInfo) string {
	if variant == nil {
		return "keep_first1_last4"
	}
	if variant.Config.MaskRule == "" {
		return "keep_first1_last4"
	}
	return variant.Config.MaskRule
}

func isFresh(input MatcherInput) bool {
	if input.Receipt.ReceiptTime.IsZero() {
		return false
	}
	now := input.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	loc := time.UTC
	if input.Variant != nil && input.Variant.Config.Time.Zone != "" {
		if loaded, err := time.LoadLocation(input.Variant.Config.Time.Zone); err == nil {
			loc = loaded
		}
	}
	limit := input.FreshnessMinutes
	if input.Context == "credit_payment" || input.Context == "subscription" {
		if input.RepaymentWindowHours > 0 {
			limit = input.RepaymentWindowHours * 60
		}
	} else if input.Variant != nil && input.Variant.Config.Freshness.MaxMinutes > 0 {
		if limit <= 0 || input.Variant.Config.Freshness.MaxMinutes < limit {
			limit = input.Variant.Config.Freshness.MaxMinutes
		}
	}
	if limit <= 0 {
		limit = 120
	}
	if input.Receipt.TimePrecision == "date" {
		receiptDay := input.Receipt.ReceiptTime.In(loc).Format("2006-01-02")
		nowDay := now.In(loc).Format("2006-01-02")
		return receiptDay == nowDay
	}
	age := now.Sub(input.Receipt.ReceiptTime)
	if age < -5*time.Minute {
		return false
	}
	return age <= time.Duration(limit)*time.Minute
}

func matchReceiver(receipt Receipt, saved []SavedAccount, maskRule string) (string, map[string]any) {
	checks := map[string]any{}
	account := matchAccount(receipt.ReceiverAcctMasked, saved, maskRule)
	name := matchName(receipt.ReceiverName, saved)
	checks["account"] = account
	checks["name"] = name
	switch account {
	case "match":
		if name != "mismatch" {
			return "strong", checks
		}
		return "weak", checks
	case "unavailable":
		if name == "match" || name == "partial" {
			return "weak", checks
		}
	}
	return "none", checks
}

func matchAccount(masked string, saved []SavedAccount, maskRule string) string {
	visible := visibleDigits(masked)
	if visible == "" {
		return "unavailable"
	}
	_, last := maskParts(maskRule)
	candidates := make([]string, 0, len(saved))
	for _, account := range saved {
		digits := ""
		if account.Kind == "wallet" {
			digits = visibleDigits(account.Phone)
		} else {
			digits = visibleDigits(account.AcctLast4)
		}
		if len(digits) > 9 {
			digits = digits[len(digits)-9:]
		}
		if digits != "" {
			candidates = append(candidates, digits)
		}
	}
	if len(candidates) == 0 {
		return "unavailable"
	}
	for _, digits := range candidates {
		if len(visible) >= len(digits) && strings.HasSuffix(visible, digits) {
			return "match"
		}
		if len(digits) >= len(visible) && strings.HasSuffix(digits, visible) && len(visible) >= last {
			return "match"
		}
	}
	return "mismatch"
}

func visibleDigits(value string) string {
	var builder strings.Builder
	for _, r := range value {
		if r >= '0' && r <= '9' {
			builder.WriteRune(r)
		}
	}
	return builder.String()
}

func maskParts(rule string) (int, int) {
	if match := keepPattern.FindStringSubmatch(rule); len(match) == 3 {
		first, _ := strconv.Atoi(match[1])
		last, _ := strconv.Atoi(match[2])
		return first, last
	}
	if match := lastPattern.FindStringSubmatch(rule); len(match) == 2 {
		last, _ := strconv.Atoi(match[1])
		return 0, last
	}
	return 1, 4
}

func matchName(name string, saved []SavedAccount) string {
	tokens := nameTokens(name)
	if len(tokens) == 0 {
		return "unavailable"
	}
	best := 0.0
	found := false
	for _, account := range saved {
		other := nameTokens(account.HolderName)
		if len(other) == 0 {
			continue
		}
		found = true
		score := jaccard(tokens, other)
		if score > best {
			best = score
		}
	}
	if !found {
		return "unavailable"
	}
	if best >= 0.6 {
		return "match"
	}
	if best >= 0.3 {
		return "partial"
	}
	return "mismatch"
}

func nameTokens(value string) []string {
	value = strings.ToUpper(value)
	value = namePunctuationPattern.ReplaceAllString(value, " ")
	unique := make(map[string]bool)
	for _, token := range strings.Fields(value) {
		if titleWords[token] || len(token) < 2 {
			continue
		}
		unique[token] = true
	}
	tokens := make([]string, 0, len(unique))
	for token := range unique {
		tokens = append(tokens, token)
	}
	return tokens
}

func jaccard(left []string, right []string) float64 {
	sets := make(map[string]bool, len(left))
	for _, token := range left {
		sets[token] = true
	}
	intersection := 0
	for _, token := range right {
		if sets[token] {
			intersection++
		}
	}
	union := len(sets) + len(right) - intersection
	if union == 0 {
		return 0
	}
	return float64(intersection) / float64(union)
}

var (
	namePunctuationPattern = regexp.MustCompile(`[^A-Za-z0-9 ]+`)
	titleWords             = map[string]bool{
		"MR": true, "MRS": true, "MS": true, "DR": true, "ENG": true,
		"PLC": true, "LLC": true, "LTD": true, "CO": true, "AND": true,
	}
)
