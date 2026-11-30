package verify

import (
	"context"
	"testing"

	"github.com/shetoader/backend/internal/verify/hooks"
)

func TestCBEFTRefNeverMatchesCurrentVariant(t *testing.T) {
	raw := `{
		"detect": {"hosts": ["mbreciept.cbe.com.et"], "ref_regex": "^(fHCx|v2-)[A-Za-z0-9_-]{14,24}$", "priority": 10},
		"inputs": [{"name": "receipt_id", "from": "url.path[0]", "required": true}],
		"request": {"method": "GET", "url": "https://mb.cbe.com.et/api/v1/transactions/public/transaction-detail/{receipt_id}", "headers": {"X-App-ID":"$secret.cbe_app_id","X-App-Version":"$secret.cbe_app_ver"}, "timeout_ms": 6000, "retries": 0, "allow_hosts": ["mb.cbe.com.et"]},
		"response": {"kind": "json", "not_found": [{"contains": "Invalid or tampered"}], "not_found_confidence": "definitive", "map": {"amount":"$.amount","reference":"$.reference"}},
		"mask_rule": "keep_first1_last4",
		"time": {"zone": "Africa/Addis_Ababa", "precision": "datetime"},
		"ocr_viable": false,
		"limits": {"rps": 5, "concurrency": 10},
		"freshness": {"max_minutes": 120}
	}`
	cfg, err := ParseVariantConfig([]byte(raw))
	if err != nil {
		t.Fatalf("parse config: %v", err)
	}
	variant := VariantInfo{
		Provider: "cbe",
		Variant:  "cbe.current",
		Enabled:  true,
		Config:   cfg,
	}
	registry := NewRegistry(nil, Config{})
	registry.replace(map[string]VariantInfo{variant.Variant: variant})
	detector := NewDetector(hooks.NewRegistry())

	for _, input := range []ScanInput{
		{Text: "FT1234567890", Source: "ocr"},
		{Text: "https://mbreciept.cbe.com.et/FT1234567890", Source: "link"},
	} {
		result := detector.Detect(context.Background(), input, registry.Snapshot())
		if len(result.Matches) != 0 {
			t.Fatalf("FT ref matched cbe.current for %+v: %+v", input, result.Matches)
		}
	}
}
