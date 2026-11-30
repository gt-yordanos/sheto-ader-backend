package verify

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/shetoader/backend/internal/identity"
)

func dynamicReceiptJSON() string {
	return fmt.Sprintf(`{
		"amount": "125.00",
		"currency": "ETB",
		"payer": "Abebe Bekele",
		"payer_acct": "1111112222",
		"receiver": "Abebe Shop",
		"receiver_acct": "3333334444",
		"date": %q,
		"reference": "fHCx12345678901234"
	}`, time.Now().UTC().Add(-time.Minute).Format(time.RFC3339))
}

func createRequest() CreateVerificationRequest {
	return CreateVerificationRequest{
		ClientID: uuid.New(),
		Context:  "sale",
		Source:   "qr",
		Text:     "fHCx12345678901234",
		Extra:    map[string]string{},
	}
}

func TestVerificationRetryDoesNotHitBankTwice(t *testing.T) {
	store := newFakeStore()
	fetcher := &countingFetcher{response: jsonFetchResult(dynamicReceiptJSON())}
	svc := testService(t, store, fetcher, testVariant(t, "https://bank.test/receipt/{receipt_id}", "bank.test"))
	principal := identity.Principal{UserID: uuid.New(), BusinessID: uuid.New(), Role: "cashier"}
	request := createRequest()
	hash := []byte("request-hash-1")

	first, err := svc.Create(context.Background(), principal, request, hash)
	if err != nil {
		t.Fatalf("first create: %v", err)
	}
	if fetcher.count() != 1 {
		t.Fatalf("bank calls after first create = %d, want 1", fetcher.count())
	}
	second, err := svc.Create(context.Background(), principal, request, hash)
	if err != nil {
		t.Fatalf("second create: %v", err)
	}
	if fetcher.count() != 1 {
		t.Fatalf("bank calls after replay = %d, want 1", fetcher.count())
	}
	if second.HTTPStatus != 200 || second.ID != first.ID || second.Outcome != first.Outcome {
		t.Fatalf("replay response = %+v, first = %+v", second, first)
	}
	_, err = svc.Create(context.Background(), principal, request, []byte("different-hash"))
	if apiErrorCode(err) != "IDEMPOTENCY_MISMATCH" {
		t.Fatalf("mismatch code = %q, want IDEMPOTENCY_MISMATCH", apiErrorCode(err))
	}
	if fetcher.count() != 1 {
		t.Fatalf("bank calls after mismatched replay = %d, want 1", fetcher.count())
	}
}

func TestRejectedScanDoesNotClaimAndRedactsRawMin(t *testing.T) {
	store := newFakeStore()
	store.saved = []SavedAccount{{Provider: "testbank", HolderName: "Other Person", AcctLast4: "9999", Kind: "bank"}}
	fetcher := &countingFetcher{response: jsonFetchResult(dynamicReceiptJSON())}
	svc := testService(t, store, fetcher, testVariant(t, "https://bank.test/receipt/{receipt_id}", "bank.test"))
	principal := identity.Principal{UserID: uuid.New(), BusinessID: uuid.New(), Role: "cashier"}
	response, err := svc.Create(context.Background(), principal, createRequest(), []byte("hash-rejected"))
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if response.Outcome != "receiver_mismatch" || response.PrimaryReason != "receiver_mismatch" {
		t.Fatalf("outcome = %q reason = %q", response.Outcome, response.PrimaryReason)
	}
	if store.claimCalls != 0 {
		t.Fatalf("claim calls = %d, want 0 for rejected scan", store.claimCalls)
	}
	encoded := encodeJSONForTest(t, response.RawMin)
	for _, value := range []string{"1111112222", "3333334444", "raw", "ocr_text"} {
		if strings.Contains(encoded, value) {
			t.Fatalf("raw_min contains %q", value)
		}
	}
	if _, ok := response.Checks["__input"]; ok {
		t.Fatal("response exposes internal input metadata")
	}
	if len(response.PayerAcctMasked) > 0 && strings.Contains(response.PayerAcctMasked, "1234567890") {
		t.Fatal("payer account is not masked")
	}
}

func TestScanAbuseEventAtThreshold(t *testing.T) {
	store := newFakeStore()
	store.rejections = 5
	store.saved = []SavedAccount{{Provider: "testbank", HolderName: "Other Person", AcctLast4: "9999", Kind: "bank"}}
	fetcher := &countingFetcher{response: jsonFetchResult(dynamicReceiptJSON())}
	svc := testService(t, store, fetcher, testVariant(t, "https://bank.test/receipt/{receipt_id}", "bank.test"))
	principal := identity.Principal{UserID: uuid.New(), BusinessID: uuid.New(), Role: "cashier"}
	_, err := svc.Create(context.Background(), principal, createRequest(), []byte("hash-abuse"))
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if len(store.securityEvents) != 1 || store.securityEvents[0].Kind != "verification_scan_abuse" {
		t.Fatalf("security events = %+v", store.securityEvents)
	}
}
