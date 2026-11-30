package verify

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

func testVariant(t *testing.T, target string, allowHost string) VariantInfo {
	t.Helper()
	raw := fmt.Sprintf(`{
		"detect": {"hosts": ["bank.test"], "ref_regex": "^fHCx[A-Za-z0-9_-]{14,24}$", "priority": 1},
		"inputs": [{"name": "receipt_id", "from": "text.token[0]", "required": true}],
		"request": {
			"method": "GET", "url": %q,
			"headers": {"X-App-ID": "test-app"},
			"timeout_ms": 1000, "retries": 0, "allow_hosts": [%q]
		},
		"response": {
			"kind": "json",
			"not_found": [{"contains": "Invalid or tampered"}],
			"not_found_confidence": "definitive",
			"map": {
				"amount": "$.amount", "currency": "$.currency",
				"payer": "$.payer", "payer_acct": "$.payer_acct",
				"receiver": "$.receiver", "receiver_acct": "$.receiver_acct",
				"time": "$.date", "reference": "$.reference"
			}
		},
		"mask_rule": "keep_first1_last4",
		"time": {"zone": "UTC", "precision": "datetime"},
		"ocr_viable": true,
		"limits": {"rps": 5, "concurrency": 10},
		"freshness": {"max_minutes": 120}
	}`, target, allowHost)
	cfg, err := ParseVariantConfig([]byte(raw))
	if err != nil {
		t.Fatalf("parse variant config: %v", err)
	}
	return VariantInfo{
		Provider: "testbank",
		Variant:  "test_v1",
		Egress:   "default",
		Version:  1,
		Enabled:  true,
		Config:   cfg,
	}
}

func testService(t *testing.T, store verificationStore, fetcher bankFetcher, variant VariantInfo) *Service {
	t.Helper()
	registry := NewRegistry(nil, Config{})
	registry.replace(map[string]VariantInfo{variant.Variant: variant})
	return &Service{
		cfg:      Config{SyncBudget: 5 * time.Second, RawMinRetentionDays: 90},
		store:    store,
		registry: registry,
		detector: NewDetector(nil),
		fetcher:  fetcher,
		limiter:  newVerifyLimiter(100, time.Minute),
		cache:    newResultCache(16),
	}
}

func jsonFetchResult(body string) *FetchResult {
	return &FetchResult{
		Status:             200,
		ContentType:        "application/json",
		Body:               []byte(body),
		NotFoundConfidence: "definitive",
	}
}

func encodeJSONForTest(t *testing.T, value any) string {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(encoded)
}
