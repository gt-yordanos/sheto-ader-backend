package verify

import (
	"strings"
	"testing"
	"time"
)

func matcherReceipt() Receipt {
	return Receipt{
		Provider:           "testbank",
		Variant:            "test_v1",
		CanonicalRef:       "ABC12345",
		AmountSantim:       12500,
		ReceiverName:       "ABEBE SHOP",
		ReceiverAcctMasked: "3****4444",
		ReceiptTime:        time.Now().UTC().Add(-10 * time.Minute),
		TimePrecision:      "datetime",
	}
}

func matcherVariant() *VariantInfo {
	return &VariantInfo{Provider: "testbank", Variant: "test_v1", Config: VariantConfig{
		MaskRule:  "keep_first1_last4",
		Freshness: FreshnessConfig{MaxMinutes: 120},
	}}
}

func TestMatchReceiptStrongWeakNone(t *testing.T) {
	receipt := matcherReceipt()
	now := time.Now().UTC()
	saved := []SavedAccount{{Provider: "testbank", HolderName: "Abebe Shop", AcctLast4: "4444", Kind: "bank"}}
	strong := MatchReceipt(MatcherInput{Receipt: receipt, Variant: matcherVariant(), Saved: saved, Now: now, Context: "sale"})
	if strong.Outcome != "verified" || strong.ReceiverMatch != "strong" {
		t.Fatalf("strong result = %+v", strong)
	}
	weak := MatchReceipt(MatcherInput{
		Receipt: receipt, Variant: matcherVariant(), Now: now, Context: "sale",
		Saved: []SavedAccount{{Provider: "testbank", HolderName: "Abebe Shop", Kind: "bank"}},
	})
	if weak.Outcome != "receiver_weak" || weak.ReceiverMatch != "weak" {
		t.Fatalf("weak result = %+v", weak)
	}
	none := MatchReceipt(MatcherInput{
		Receipt: receipt, Variant: matcherVariant(), Now: now, Context: "sale",
		Saved: []SavedAccount{{Provider: "testbank", HolderName: "Other Person", AcctLast4: "9999", Kind: "bank"}},
	})
	if none.Outcome != "receiver_mismatch" || none.ReceiverMatch != "none" || none.PrimaryReason != "receiver_mismatch" {
		t.Fatalf("none result = %+v", none)
	}
}

func TestMatchReceiptStaleAndDuplicate(t *testing.T) {
	receipt := matcherReceipt()
	receipt.ReceiptTime = time.Now().UTC().Add(-5 * time.Hour)
	saved := []SavedAccount{{Provider: "testbank", HolderName: "Abebe Shop", AcctLast4: "4444", Kind: "bank"}}
	stale := MatchReceipt(MatcherInput{Receipt: receipt, Variant: matcherVariant(), Saved: saved, Now: time.Now().UTC(), Context: "sale"})
	if stale.Outcome != "stale" || stale.PrimaryReason != "stale" {
		t.Fatalf("stale result = %+v", stale)
	}
	duplicate := MatchReceipt(MatcherInput{
		Receipt: matcherReceipt(), Variant: matcherVariant(), Saved: saved, Now: time.Now().UTC(), Context: "sale",
		Claim: ClaimOwner{Exists: true, SameBusiness: false},
	})
	if duplicate.Outcome != "duplicate" || duplicate.PrimaryReason != "duplicate" {
		t.Fatalf("duplicate result = %+v", duplicate)
	}
	both := MatchReceipt(MatcherInput{
		Receipt: receipt, Variant: matcherVariant(), Saved: saved, Now: time.Now().UTC(), Context: "sale",
		Claim: ClaimOwner{Exists: true},
	})
	if both.PrimaryReason != "duplicate" {
		t.Fatalf("reason order = %q, want duplicate", both.PrimaryReason)
	}
	noneAndStale := MatchReceipt(MatcherInput{
		Receipt: receipt, Variant: matcherVariant(), Now: time.Now().UTC(), Context: "sale",
		Saved: []SavedAccount{{Provider: "testbank", HolderName: "Other Person", AcctLast4: "9999", Kind: "bank"}},
	})
	if noneAndStale.PrimaryReason != "receiver_mismatch" {
		t.Fatalf("reason order = %q, want receiver_mismatch", noneAndStale.PrimaryReason)
	}
}

func TestMatchReceiptAmountShort(t *testing.T) {
	short := MatchReceipt(MatcherInput{
		Receipt: matcherReceipt(), Variant: matcherVariant(), Now: time.Now().UTC(), Context: "sale",
		Saved:                []SavedAccount{{Provider: "testbank", HolderName: "Abebe Shop", AcctLast4: "4444", Kind: "bank"}},
		ExpectedAmountSantim: 20000,
	})
	if short.Outcome != "amount_short" || short.PrimaryReason != "amount_short" {
		t.Fatalf("short result = %+v", short)
	}
}

func TestRedactionRemovesSensitiveFields(t *testing.T) {
	receipt := matcherReceipt()
	receipt.PayerAcctMasked = "1****2222"
	raw := receipt.Redacted()
	for _, key := range []string{"body", "raw", "ocr", "ocr_text", "token", "payer_acct", "receiver_acct", "headers", "customer_info"} {
		if _, ok := raw[key]; ok {
			t.Fatalf("raw_min contains sensitive key %q", key)
		}
	}
	encoded := encodeJSONForTest(t, raw)
	for _, value := range []string{"1111112222", "3333334444", "raw bank response", "$secret.app_id"} {
		if strings.Contains(encoded, value) {
			t.Fatalf("raw_min contains sensitive value %q", value)
		}
	}
	if raw["payer_acct_masked"] != "1****2222" {
		t.Fatalf("payer_acct_masked = %v", raw["payer_acct_masked"])
	}
}
