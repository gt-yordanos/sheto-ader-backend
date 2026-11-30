package verify

import (
	"context"
	"strings"
	"testing"

	"github.com/shetoader/backend/internal/verify/hooks"
)

func TestVariantConfigValidation(t *testing.T) {
	valid := `{
		"detect": {"hosts": ["bank.test"], "ref_regex": "^[A-Z]{2}[0-9]{8}$", "priority": 5},
		"inputs": [{"name": "receipt_id", "from": "url.path[0]", "required": true}],
		"request": {"method": "GET", "url": "https://bank.test/{receipt_id}", "headers": {"X-App": "$secret.app_id"}, "timeout_ms": 1000, "retries": 1, "allow_hosts": ["bank.test"]},
		"response": {"kind": "json", "not_found_confidence": "definitive", "map": {"amount": "$.amount", "reference": "$.ref"}},
		"mask_rule": "keep_first1_last4",
		"time": {"zone": "Africa/Addis_Ababa", "precision": "datetime"},
		"ocr_viable": true,
		"limits": {"rps": 5, "concurrency": 2},
		"freshness": {"max_minutes": 120}
	}`
	if _, err := ParseVariantConfig([]byte(valid)); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}
	invalid := []string{
		strings.Replace(valid, "https://bank.test/", "http://bank.test/", 1),
		strings.Replace(valid, "\"bank.test\"]}", "\"evil.test\"]}", 1),
		strings.Replace(valid, "^[A-Z]{2}[0-9]{8}$", "^[", 1),
		strings.Replace(valid, "keep_first1_last4", "show_all", 1),
		strings.Replace(valid, "\"kind\": \"json\"", "\"kind\": \"xml\"", 1),
	}
	for i, raw := range invalid {
		if _, err := ParseVariantConfig([]byte(raw)); err == nil {
			t.Fatalf("invalid config %d accepted", i)
		}
	}
}

func TestRegistryDisablesUncallableVariants(t *testing.T) {
	raw := `{
		"detect": {"hosts": ["bank.test"], "priority": 1},
		"inputs": [],
		"request": {"method": "GET", "url": "https://bank.test/r", "headers": {}, "timeout_ms": 1000, "retries": 0, "allow_hosts": ["bank.test"]},
		"response": {"kind": "json", "not_found_confidence": "inconclusive", "map": {}},
		"mask_rule": "none",
		"time": {"zone": "UTC", "precision": "datetime"},
		"limits": {},
		"freshness": {}
	}`
	base := VariantInfo{Provider: "bank", Variant: "v1", Enabled: true, HasFixtures: true}
	ready := applyVariantEligibility(base, "published", raw)
	if !ready.Enabled {
		t.Fatalf("ready variant disabled: %q", ready.DisabledWhy)
	}
	for name, variant := range map[string]VariantInfo{
		"needs_sample": applyVariantEligibility(VariantInfo{Provider: "bank", ProviderStatus: "needs_sample", Variant: "v1", Enabled: true, HasFixtures: true}, "published", raw),
		"no_fixtures":  applyVariantEligibility(VariantInfo{Provider: "bank", Variant: "v1", Enabled: true}, "published", raw),
		"detect_only":  applyVariantEligibility(VariantInfo{Provider: "bank", Variant: "v1", Enabled: true, HasFixtures: true, DetectOnly: true}, "published", raw),
		"draft":        applyVariantEligibility(base, "draft", raw),
	} {
		if variant.Enabled {
			t.Fatalf("%s variant must be disabled", name)
		}
	}
}

func TestSecretsAreResolvedInternally(t *testing.T) {
	variant := testVariant(t, "https://bank.test/receipt/{receipt_id}", "bank.test")
	variant.Config.Request.Headers["X-App-ID"] = "$secret.app_id"
	registry := NewRegistry(nil, Config{})
	registry.replace(map[string]VariantInfo{variant.Variant: variant})
	snapshot := encodeJSONForTest(t, registry.Snapshot())
	if !strings.Contains(snapshot, "$secret.app_id") {
		t.Fatal("snapshot should keep secret references only")
	}
	resolver := StaticSecretResolver{"testbank.app_id": "super-secret-value"}
	headers, err := resolveHeaders(context.Background(), resolver, variant.Provider, variant.Config.Request.Headers)
	if err != nil {
		t.Fatalf("resolve headers: %v", err)
	}
	if headers["X-App-ID"] != "super-secret-value" {
		t.Fatalf("resolved header = %q", headers["X-App-ID"])
	}
	if strings.Contains(encodeJSONForTest(t, registry.Snapshot()), "super-secret-value") {
		t.Fatal("snapshot exposed resolved secret")
	}
}

func TestQRWinsAndFlagsConflict(t *testing.T) {
	variant := testVariant(t, "https://bank.test/receipt/{receipt_id}", "bank.test")
	variant.Config.Detect.RefRegex = `^REG[A-Z0-9]{4}$`
	hookRegistry := hooks.NewRegistry()
	hookRegistry.Register(hooks.FuncDecoder{
		DecoderName:  "telebirr_like",
		ProviderList: []string{"testbank"},
		DecodeFunc: func(_ context.Context, _ string) (hooks.Result, bool) {
			return hooks.Result{Provider: "testbank", Variant: "test_v1", Ref: "HOOK1234"}, true
		},
	})
	registry := NewRegistry(nil, Config{})
	registry.replace(map[string]VariantInfo{variant.Variant: variant})
	result := NewDetector(hookRegistry).Detect(context.Background(),
		ScanInput{Text: "HOOK1234 REG1234", Source: "qr"}, registry.Snapshot())
	if !result.Conflicts || len(result.Matches) != 1 || result.Matches[0].Ref != "HOOK1234" {
		t.Fatalf("detection = %+v", result)
	}
}

func TestHookRegistryRegistration(t *testing.T) {
	registry := hooks.NewRegistry()
	registry.Register(hooks.FuncDecoder{
		DecoderName:  "telebirr_like",
		ProviderList: []string{"telebirr"},
		DecodeFunc: func(_ context.Context, raw string) (hooks.Result, bool) {
			if !strings.HasPrefix(raw, "TB-") {
				return hooks.Result{}, false
			}
			return hooks.Result{Provider: "telebirr", Ref: strings.TrimPrefix(raw, "TB-")}, true
		},
	})
	results := registry.Decode(context.Background(), "TB-ABC123")
	if len(results) != 1 || results[0].Ref != "ABC123" {
		t.Fatalf("hook results = %+v", results)
	}
}
