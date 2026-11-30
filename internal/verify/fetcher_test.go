package verify

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/shetoader/backend/internal/verify/hooks"
)

func TestFetcherAllowsConfiguredHost(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/receipt/ABC123" {
			t.Errorf("unexpected path %q", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"reference":"ABC123"}`))
	}))
	defer server.Close()
	host := strings.TrimPrefix(server.URL, "https://")
	variant := testVariant(t, server.URL+"/receipt/{receipt_id}", host)
	fetcher, err := NewFetcher(FetchOptions{Client: server.Client()})
	if err != nil {
		t.Fatalf("new fetcher: %v", err)
	}
	result, err := fetcher.Fetch(context.Background(), &variant, map[string]string{"receipt_id": "ABC123"})
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if result.Status != http.StatusOK {
		t.Fatalf("status = %d, want 200", result.Status)
	}
}

func TestFetcherRejectsArbitraryHostAndPort(t *testing.T) {
	variant := testVariant(t, "https://evil.example/receipt/{receipt_id}", "evil.example")
	variant.Config.Request.AllowHosts = []string{"bank.test"}
	fetcher, err := NewFetcher(FetchOptions{})
	if err != nil {
		t.Fatalf("new fetcher: %v", err)
	}
	_, err = fetcher.Fetch(context.Background(), &variant, map[string]string{"receipt_id": "ABC123"})
	if !isError(err, ErrSSRF) {
		t.Fatalf("arbitrary host error = %v, want target_not_allowed", err)
	}

	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	defer server.Close()
	parsed, _ := url.Parse(server.URL)
	variant = testVariant(t, server.URL+"/receipt/{receipt_id}", parsed.Host)
	variant.Config.Request.AllowHosts = []string{parsed.Hostname()}
	_, err = fetcher.Fetch(context.Background(), &variant, map[string]string{"receipt_id": "ABC123"})
	if !isError(err, ErrSSRF) {
		t.Fatalf("arbitrary port error = %v, want target_not_allowed", err)
	}
}

func TestFetcherRejectsRedirect(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "https://evil.example/steal")
		w.WriteHeader(http.StatusFound)
	}))
	defer server.Close()
	host := strings.TrimPrefix(server.URL, "https://")
	variant := testVariant(t, server.URL+"/receipt/{receipt_id}", host)
	client := server.Client()
	client.CheckRedirect = refuseRedirect
	fetcher, err := NewFetcher(FetchOptions{Client: client})
	if err != nil {
		t.Fatalf("new fetcher: %v", err)
	}
	_, err = fetcher.Fetch(context.Background(), &variant, map[string]string{"receipt_id": "ABC123"})
	if !isError(err, ErrRedirect) {
		t.Fatalf("redirect error = %v, want redirect_refused", err)
	}
}

func TestFetcherRejectsOversizedBody(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(strings.Repeat("x", 4096)))
	}))
	defer server.Close()
	host := strings.TrimPrefix(server.URL, "https://")
	variant := testVariant(t, server.URL+"/receipt/{receipt_id}", host)
	fetcher, err := NewFetcher(FetchOptions{Client: server.Client(), MaxBodyBytes: 64})
	if err != nil {
		t.Fatalf("new fetcher: %v", err)
	}
	_, err = fetcher.Fetch(context.Background(), &variant, map[string]string{"receipt_id": "ABC123"})
	if !isError(err, ErrBodyTooLarge) {
		t.Fatalf("oversized body error = %v, want body_too_large", err)
	}
}

func TestFetcherRequiresTLSVerification(t *testing.T) {
	transport := DefaultTransport()
	if transport.TLSClientConfig == nil || transport.TLSClientConfig.InsecureSkipVerify {
		t.Fatal("TLS verification must remain enabled")
	}
	if transport.TLSClientConfig.MinVersion < 0x0303 {
		t.Fatal("TLS minimum version must be at least 1.2")
	}
	fetcher, err := NewFetcher(FetchOptions{})
	if err != nil {
		t.Fatalf("new fetcher: %v", err)
	}
	client, ok := fetcher.client.Transport.(*http.Transport)
	if !ok || client.TLSClientConfig.InsecureSkipVerify {
		t.Fatal("default client must use verified TLS")
	}
}

func TestDetectorOCRFixupAndAmbiguity(t *testing.T) {
	variant := testVariant(t, "https://bank.test/receipt/{receipt_id}", "bank.test")
	variant.Config.Detect.RefRegex = `^1234[0-9]{4}$`
	other := variant
	other.Provider = "otherbank"
	other.Variant = "test_v2"
	registry := NewRegistry(nil, Config{})
	registry.replace(map[string]VariantInfo{
		"test_v1": variant,
		"test_v2": other,
	})
	detector := NewDetector(nil)
	result := detector.Detect(context.Background(), ScanInput{Text: "ref 1234O567", Source: "ocr"}, registry.Snapshot())
	if len(result.Matches) == 0 {
		t.Fatal("expected OCR digit fixup match")
	}
	if result.Matches[0].Ref != "12340567" {
		t.Fatalf("ref = %q, want 12340567", result.Matches[0].Ref)
	}
	if !result.Ambiguous {
		t.Fatal("expected ambiguous result for two providers")
	}
	decoded := hooks.URLDecoder{}
	hookResult, ok := decoded.Decode(context.Background(), "https://bank.test/api/fHCx12345678901234")
	if !ok || hookResult.Ref != "fHCx12345678901234" {
		t.Fatalf("URL hook result = %+v, ok = %v", hookResult, ok)
	}
}

func isError(err error, target error) bool {
	return errors.Is(err, target)
}
