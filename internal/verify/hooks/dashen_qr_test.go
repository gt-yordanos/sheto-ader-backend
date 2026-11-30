package hooks

import (
	"context"
	"testing"
)

func TestDashenQRDecoder(t *testing.T) {
	token := dashenQRToken("B22WDTI00SAMPLE1", "0123456789abcdef0123456789abcdef")
	result, ok := DashenQRDecoder{}.Decode(context.Background(), token)
	if !ok {
		t.Fatal("expected decode")
	}
	if result.Provider != "dashen" || result.Variant != "dashen.current" || result.Ref != "B22WDTI00SAMPLE1" {
		t.Fatalf("unexpected result: %+v", result)
	}
	if result.Params["ft_ref"] != "B22WDTI00SAMPLE1" {
		t.Fatalf("unexpected params: %+v", result.Params)
	}
}

func TestDashenQRDecoderRejectsRawReference(t *testing.T) {
	if _, ok := (DashenQRDecoder{}).Decode(context.Background(), "B22WDTI00SAMPLE1"); ok {
		t.Fatal("expected raw reference to fail")
	}
}

func TestDashenQRDecoderRejectsBadStructure(t *testing.T) {
	token := dashenQRToken("B22WDTI00SAMPLE1", "0123456789abcdef0123456789abcdef")
	token = token[:len(token)-1]
	if _, ok := (DashenQRDecoder{}).Decode(context.Background(), token); ok {
		t.Fatal("expected malformed token to fail")
	}
}

func TestDefaultRegistryIncludesDashenQR(t *testing.T) {
	registry := DefaultRegistry()
	token := dashenQRToken("B22WDTI00SAMPLE1", "0123456789abcdef0123456789abcdef")
	results := registry.Decode(context.Background(), token)
	found := false
	for _, result := range results {
		if result.Provider == "dashen" && result.Ref == "B22WDTI00SAMPLE1" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("dashen result not found: %+v", results)
	}
}
