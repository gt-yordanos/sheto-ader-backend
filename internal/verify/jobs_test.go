package verify

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
)

func verificationForJob(outcome string, version int64, inputFP []byte) Verification {
	checks := map[string]any{
		"__input": map[string]any{
			"provider":               "testbank",
			"variant":                "test_v1",
			"ref":                    "fHCx12345678901234",
			"params":                 map[string]string{"receipt_id": "fHCx12345678901234"},
			"expected_amount_santim": 0,
		},
	}
	encoded, _ := json.Marshal(checks)
	return Verification{
		ID:            uuid.New(),
		BusinessID:    uuid.New(),
		ClientID:      uuid.New(),
		Outcome:       outcome,
		Checks:        encoded,
		InputFP:       inputFP,
		ConfigVersion: sql.NullInt64{Int64: version, Valid: version > 0},
		CreatedAt:     time.Now().UTC(),
	}
}

func TestReverifySkipsVerifiedWithValidFingerprint(t *testing.T) {
	variant := testVariant(t, "https://bank.test/receipt/{receipt_id}", "bank.test")
	store := newFakeStore()
	store.candidates = []Verification{verificationForJob("verified", 1, []byte("fingerprint"))}
	fetcher := &countingFetcher{response: jsonFetchResult(dynamicReceiptJSON())}
	svc := testService(t, store, fetcher, variant)
	checked, err := svc.Reverify(context.Background())
	if err != nil {
		t.Fatalf("reverify: %v", err)
	}
	if checked != 0 || fetcher.count() != 0 {
		t.Fatalf("checked = %d, bank calls = %d; want 0", checked, fetcher.count())
	}
}

func TestReverifyReprocessesPending(t *testing.T) {
	variant := testVariant(t, "https://bank.test/receipt/{receipt_id}", "bank.test")
	store := newFakeStore()
	pending := verificationForJob("pending", 0, []byte("fingerprint"))
	store.candidates = []Verification{pending}
	store.byID[pending.ID] = pending
	fetcher := &countingFetcher{response: jsonFetchResult(dynamicReceiptJSON())}
	svc := testService(t, store, fetcher, variant)
	checked, err := svc.Reverify(context.Background())
	if err != nil {
		t.Fatalf("reverify: %v", err)
	}
	if checked != 1 || fetcher.count() != 1 {
		t.Fatalf("checked = %d, bank calls = %d", checked, fetcher.count())
	}
	if store.byID[pending.ID].Outcome != "receiver_mismatch" {
		t.Fatalf("outcome = %q, want receiver_mismatch", store.byID[pending.ID].Outcome)
	}
}

func TestProbeWritesSanitizedHealth(t *testing.T) {
	variant := testVariant(t, "https://bank.test/receipt/{receipt_id}", "bank.test")
	variant.Config.Detect.ProbeRef = "PROBE12345"
	store := newFakeStore()
	response := jsonFetchResult(`{"message":"Invalid or tampered"}`)
	response.NotFound = true
	fetcher := &countingFetcher{response: response}
	svc := testService(t, store, fetcher, variant)
	checked, err := svc.Probe(context.Background())
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if checked != 1 || len(store.health) != 1 || store.health[0] != variant.Variant {
		t.Fatalf("checked = %d, health = %+v", checked, store.health)
	}
}

func TestPurgeRawUsesRetentionDays(t *testing.T) {
	svc := &Service{cfg: Config{RawMinRetentionDays: 30}, store: newFakeStore()}
	removed, err := svc.PurgeRaw(context.Background(), 0)
	if err != nil || removed != 0 {
		t.Fatalf("purge = %d, err = %v", removed, err)
	}
}
