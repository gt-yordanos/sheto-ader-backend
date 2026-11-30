package verify

import (
	"context"
	"encoding/json"
	"time"
)

type storedInput struct {
	Provider             string            `json:"provider"`
	Variant              string            `json:"variant"`
	Ref                  string            `json:"ref"`
	Params               map[string]string `json:"params"`
	ExpectedAmountSantim int64             `json:"expected_amount_santim"`
}

func (s *Service) Reverify(ctx context.Context) (int, error) {
	items, err := s.store.ReverifyCandidates(ctx, 100)
	if err != nil {
		return 0, err
	}
	checked := 0
	for i := range items {
		item := &items[i]
		if ctx.Err() != nil {
			break
		}
		input, ok := storedInputFrom(item.Checks)
		if !ok {
			continue
		}
		variant, ok := s.registry.Snapshot().Variants[input.Variant]
		if !ok || !variant.Enabled {
			continue
		}
		if item.Outcome == "verified" && len(item.InputFP) > 0 &&
			item.ConfigVersion.Valid && int(item.ConfigVersion.Int64) == variant.Version {
			continue
		}
		s.reverifyOne(ctx, item, variant, input)
		checked++
	}
	return checked, nil
}

func (s *Service) reverifyOne(ctx context.Context, v *Verification, variant VariantInfo, input storedInput) {
	checks := map[string]any{}
	_ = json.Unmarshal(v.Checks, &checks)
	result, err := s.fetcher.Fetch(ctx, &variant, input.Params)
	if err != nil {
		checks["message"] = SanitizeError(err)
		setOutcome(v, "unreachable", SanitizeError(err), checks)
		_ = s.store.UpdateResult(ctx, *v)
		return
	}
	receipt, err := ParseResponse(ctx, result, &variant, ParseOptions{Ref: input.Ref})
	if err != nil {
		checks["message"] = "receipt_parse_failed"
		setOutcome(v, "parse_error", "receipt_parse_failed", checks)
		_ = s.store.UpdateResult(ctx, *v)
		return
	}
	if receipt.NotFound {
		checks["message"] = notFoundMessage("link", receipt.NotFoundConfidence)
		setOutcome(v, "not_found", checks["message"].(string), checks)
		_ = s.store.UpdateResult(ctx, *v)
		return
	}
	settings, err := s.store.BusinessSettings(ctx, v.BusinessID)
	if err != nil {
		settings = BusinessSettings{FreshnessMinutes: 120, RepaymentWindowHours: 48}
	}
	saved, err := s.store.SavedAccounts(ctx, v.BusinessID, input.Provider)
	if err != nil {
		saved = nil
	}
	outcome := MatchReceipt(MatcherInput{
		Receipt:              receipt,
		Variant:              &variant,
		Saved:                saved,
		Now:                  time.Now().UTC(),
		Context:              v.Context,
		FreshnessMinutes:     settings.FreshnessMinutes,
		RepaymentWindowHours: settings.RepaymentWindowHours,
		ExpectedAmountSantim: input.ExpectedAmountSantim,
	})
	for key, value := range outcome.Checks {
		checks[key] = value
	}
	applyReceipt(v, receipt)
	setOutcome(v, outcome.Outcome, outcome.PrimaryReason, checks)
	if outcome.Outcome == "verified" {
		s.cache.Put(cacheKey(input.Provider, v.InputFP), receipt)
	}
	_ = s.store.UpdateResult(ctx, *v)
}

func (s *Service) Probe(ctx context.Context) (int, error) {
	snap := s.registry.Snapshot()
	checked := 0
	for _, code := range snap.Order {
		if ctx.Err() != nil {
			break
		}
		variant := snap.Variants[code]
		if !variant.Enabled || variant.Config.Detect.ProbeRef == "" {
			continue
		}
		ref := variant.Config.Detect.ProbeRef
		params := map[string]string{"ref": ref}
		for _, spec := range variant.Config.Inputs {
			params[spec.Name] = ref
		}
		started := time.Now()
		result, err := s.fetcher.Fetch(ctx, &variant, params)
		latency := int(time.Since(started).Milliseconds())
		shapeOK := err == nil && result.NotFound
		errorCode := ""
		if err != nil {
			errorCode = SanitizeError(err)
		} else if !shapeOK {
			errorCode = "unexpected_shape"
		}
		if err := s.store.InsertProviderHealth(ctx, code, shapeOK, latency, errorCode); err != nil {
			return checked, err
		}
		checked++
	}
	return checked, nil
}

func (s *Service) PurgeRaw(ctx context.Context, retentionDays int) (int64, error) {
	if retentionDays <= 0 {
		retentionDays = s.cfg.RawMinRetentionDays
	}
	if retentionDays <= 0 {
		retentionDays = 90
	}
	cutoff := time.Now().UTC().AddDate(0, 0, -retentionDays)
	return s.store.PurgeRaw(ctx, cutoff)
}

func storedInputFrom(raw []byte) (storedInput, bool) {
	var checks map[string]any
	if err := json.Unmarshal(raw, &checks); err != nil {
		return storedInput{}, false
	}
	encoded, ok := checks["__input"]
	if !ok {
		return storedInput{}, false
	}
	data, err := json.Marshal(encoded)
	if err != nil {
		return storedInput{}, false
	}
	var input storedInput
	if err := json.Unmarshal(data, &input); err != nil || input.Provider == "" || input.Variant == "" {
		return storedInput{}, false
	}
	if input.Params == nil {
		input.Params = map[string]string{}
	}
	return input, true
}
