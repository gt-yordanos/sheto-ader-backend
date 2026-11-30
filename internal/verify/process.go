package verify

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

func (s *Service) process(ctx context.Context, v *Verification, request CreateVerificationRequest) {
	detection := s.detector.Detect(ctx, ScanInput{
		Text:   request.Text,
		Source: request.Source,
		Hint:   request.Hint,
		Extra:  request.Extra,
	}, s.registry.Snapshot())
	checks := map[string]any{}
	if detection.Conflicts {
		checks["qr_ocr_conflict"] = true
	}
	if detection.Ambiguous {
		checks["needs_input"] = []string{"provider"}
		checks["message"] = "provider_ambiguous"
		setOutcome(v, "ambiguous", providerReason(detection), checks)
		return
	}
	if len(detection.Matches) == 0 {
		needs := detection.NeedsInput
		if len(needs) == 0 {
			needs = []string{"provider"}
		}
		checks["needs_input"] = needs
		checks["message"] = "provider_unavailable"
		setOutcome(v, "needs_input", "provider_unavailable", checks)
		return
	}
	if len(detection.NeedsInput) > 0 {
		checks["needs_input"] = detection.NeedsInput
		checks["message"] = "input_required"
		setOutcome(v, "needs_input", "input_required", checks)
		return
	}
	match := detection.Matches[0]
	checks["__input"] = map[string]any{
		"provider":               match.Provider,
		"variant":                match.Variant,
		"ref":                    match.Ref,
		"params":                 match.Params,
		"expected_amount_santim": request.ExpectedAmountSantim,
	}
	owner, err := s.store.CheckClaim(ctx, match.Provider, match.Ref, v.BusinessID)
	if err != nil {
		setOutcome(v, "unreachable", "claim_lookup_failed", checks)
		return
	}
	if owner.Exists {
		checks["message"] = "already_used"
		if owner.SameBusiness {
			checks["claim_same_business"] = true
			checks["claimed_at"] = owner.ClaimedAt.UTC().Format(time.RFC3339)
			checks["claim_ref_id"] = owner.RefID.String()
		} else {
			checks["claim_same_business"] = false
		}
		setOutcome(v, "duplicate", "duplicate", checks)
		s.recordRejection(ctx, v)
		return
	}
	variant := variantFromMatch(match)
	receipt, found := s.cachedReceipt(match.Provider, v.InputFP)
	if !found {
		result, fetchErr := s.fetcher.Fetch(ctx, &variant, match.Params)
		if fetchErr != nil {
			checks["message"] = SanitizeError(fetchErr)
			setOutcome(v, "unreachable", SanitizeError(fetchErr), checks)
			return
		}
		receipt, err = ParseResponse(ctx, result, &variant, ParseOptions{Ref: match.Ref})
		if err != nil {
			checks["message"] = "receipt_parse_failed"
			setOutcome(v, "parse_error", "receipt_parse_failed", checks)
			return
		}
	}
	if receipt.NotFound {
		checks["message"] = notFoundMessage(request.Source, receipt.NotFoundConfidence)
		setOutcome(v, "not_found", checks["message"].(string), checks)
		return
	}
	settings, err := s.store.BusinessSettings(ctx, v.BusinessID)
	if err != nil {
		settings = BusinessSettings{FreshnessMinutes: 120, RepaymentWindowHours: 48, ScanAlertThreshold: 5}
	}
	saved, err := s.store.SavedAccounts(ctx, v.BusinessID, match.Provider)
	if err != nil {
		saved = nil
	}
	now := time.Now().UTC()
	matchResult := MatchReceipt(MatcherInput{
		Receipt:              receipt,
		Variant:              &variant,
		Saved:                saved,
		Now:                  now,
		Context:              v.Context,
		FreshnessMinutes:     settings.FreshnessMinutes,
		RepaymentWindowHours: settings.RepaymentWindowHours,
		ExpectedAmountSantim: request.ExpectedAmountSantim,
		Claim:                owner,
	})
	for key, value := range matchResult.Checks {
		checks[key] = value
	}
	if matchResult.PrimaryReason != "" {
		checks["message"] = matchResult.PrimaryReason
	}
	applyReceipt(v, receipt)
	setOutcome(v, matchResult.Outcome, matchResult.PrimaryReason, checks)
	if matchResult.Outcome == "verified" {
		s.cache.Put(cacheKey(match.Provider, v.InputFP), receipt)
	}
	if isRejected(matchResult.Outcome) {
		s.recordRejection(ctx, v)
	}
}

func (s *Service) cachedReceipt(provider string, inputFP []byte) (Receipt, bool) {
	if len(inputFP) == 0 {
		return Receipt{}, false
	}
	return s.cache.Get(cacheKey(provider, inputFP))
}

func (s *Service) recordRejection(ctx context.Context, v *Verification) {
	if !isRejected(v.Outcome) {
		return
	}
	settings, err := s.store.BusinessSettings(ctx, v.BusinessID)
	if err != nil {
		return
	}
	if settings.ScanAlertThreshold <= 0 {
		settings.ScanAlertThreshold = 5
	}
	count, err := s.store.CountRejections(ctx, v.BusinessID, v.UserID, time.Now().UTC().Add(-time.Hour))
	if err != nil || count != settings.ScanAlertThreshold {
		return
	}
	event := SecurityEvent{
		ID:         uuid.New(),
		BusinessID: v.BusinessID,
		UserID:     v.UserID,
		DeviceID:   v.DeviceID,
		Kind:       "verification_scan_abuse",
		Detail: map[string]any{
			"outcome": v.Outcome,
			"source":  v.Source,
		},
	}
	_ = s.store.InsertSecurityEvent(ctx, event)
}

func variantFromMatch(match DetectedMatch) VariantInfo {
	return VariantInfo{
		Provider: match.Provider,
		Variant:  match.Variant,
		Egress:   match.Egress,
		Version:  match.Version,
		Enabled:  true,
		Config:   match.Config,
	}
}

func applyReceipt(v *Verification, receipt Receipt) {
	v.Provider = sql.NullString{String: receipt.Provider, Valid: receipt.Provider != ""}
	v.Variant = sql.NullString{String: receipt.Variant, Valid: receipt.Variant != ""}
	v.CanonicalRef = sql.NullString{String: receipt.CanonicalRef, Valid: receipt.CanonicalRef != ""}
	v.AmountSantim = sql.NullInt64{Int64: receipt.AmountSantim, Valid: receipt.AmountSantim > 0}
	v.Currency = sql.NullString{String: receipt.Currency, Valid: receipt.Currency != ""}
	v.PayerName = sql.NullString{String: receipt.PayerName, Valid: receipt.PayerName != ""}
	v.PayerAcctMasked = sql.NullString{String: receipt.PayerAcctMasked, Valid: receipt.PayerAcctMasked != ""}
	v.ReceiverName = sql.NullString{String: receipt.ReceiverName, Valid: receipt.ReceiverName != ""}
	v.ReceiverAcctMasked = sql.NullString{String: receipt.ReceiverAcctMasked, Valid: receipt.ReceiverAcctMasked != ""}
	if !receipt.ReceiptTime.IsZero() {
		v.ReceiptTime = sql.NullTime{Time: receipt.ReceiptTime, Valid: true}
	}
	v.TimePrecision = sql.NullString{String: receipt.TimePrecision, Valid: receipt.TimePrecision != ""}
	v.ConfigVersion = sql.NullInt64{Int64: int64(receipt.Version), Valid: receipt.Version > 0}
	v.FeeSantim = sql.NullInt64{Int64: receipt.FeeSantim, Valid: receipt.FeeSantim > 0}
	v.TotalPaidSantim = sql.NullInt64{Int64: receipt.TotalPaidSantim, Valid: receipt.TotalPaidSantim > 0}
	v.TransactionType = sql.NullString{String: receipt.TransactionType, Valid: receipt.TransactionType != ""}
	raw, err := json.Marshal(receipt.Redacted())
	if err == nil {
		v.RawMin = raw
	}
}

func setOutcome(v *Verification, outcome string, reason string, checks map[string]any) {
	v.Outcome = outcome
	if reason == "" {
		v.PrimaryReason = sql.NullString{}
	} else {
		v.PrimaryReason = sql.NullString{String: reason, Valid: true}
	}
	if outcome == "verified" {
		v.ReceiverMatch = sql.NullString{}
	} else if value, ok := checks["receiver_match"].(string); ok && value != "" {
		v.ReceiverMatch = sql.NullString{String: value, Valid: true}
	}
	encoded, err := json.Marshal(checks)
	if err == nil {
		v.Checks = encoded
	}
}

func providerReason(detection Detection) string {
	if detection.Ambiguous {
		return "ambiguous_provider"
	}
	return ""
}

func notFoundMessage(source string, confidence string) string {
	if source == "ocr" {
		return "not_found_rescan"
	}
	if confidence == "definitive" {
		return "no_such_receipt"
	}
	return "receipt_not_confirmed"
}

func isRejected(outcome string) bool {
	switch outcome {
	case "receiver_mismatch", "duplicate", "stale":
		return true
	default:
		return false
	}
}
