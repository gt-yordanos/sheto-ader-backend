package hooks

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"testing"
)

func buildTelebirrQR(t *testing.T, txn string) string {
	t.Helper()
	inner := []byte{0x00, byte(len(txn))}
	inner = append(inner, []byte(txn)...)
	body := []byte{0x81, byte(len(inner))}
	body = append(body, inner...)
	crc := crc16CCITTFALSE(body)
	payload := append([]byte{}, body...)
	payload = append(payload, byte(crc>>8), byte(crc))
	hexPayload := TelebirrQRHex(payload)
	return base64.StdEncoding.EncodeToString([]byte(hexPayload))
}

func TestTelebirrQRDecoder(t *testing.T) {
	decoder := TelebirrQRDecoder{}
	qr := buildTelebirrQR(t, "DET1234567")
	result, ok := decoder.Decode(context.Background(), qr)
	if !ok {
		t.Fatal("expected decode")
	}
	if result.Provider != "telebirr" || result.Variant != "telebirr.current" || result.Ref != "DET1234567" {
		t.Fatalf("unexpected result: %+v", result)
	}
	if result.Params["txn_no"] != "DET1234567" {
		t.Fatalf("unexpected params: %+v", result.Params)
	}
}

func TestTelebirrQRDecoderRejectsBadCRC(t *testing.T) {
	decoder := TelebirrQRDecoder{}
	qr := buildTelebirrQR(t, "DET1234567")
	decoded, err := base64.StdEncoding.DecodeString(qr)
	if err != nil {
		t.Fatalf("decode base64: %v", err)
	}
	decoded[len(decoded)-1] ^= 0x01
	bad := base64.StdEncoding.EncodeToString(decoded)
	if _, ok := decoder.Decode(context.Background(), bad); ok {
		t.Fatal("expected bad CRC to fail")
	}
}

func TestTelebirrQRDecoderRejectsMissingTxn(t *testing.T) {
	decoder := TelebirrQRDecoder{}
	body := []byte{0x82, 0x01, 0x01}
	crc := crc16CCITTFALSE(body)
	payload := append([]byte{}, body...)
	payload = append(payload, byte(crc>>8), byte(crc))
	qr := base64.StdEncoding.EncodeToString([]byte(hex.EncodeToString(payload)))
	if _, ok := decoder.Decode(context.Background(), qr); ok {
		t.Fatal("expected missing txn to fail")
	}
}

func TestDefaultRegistryIncludesTelebirrQR(t *testing.T) {
	registry := DefaultRegistry()
	qr := buildTelebirrQR(t, "CHQ1234567")
	results := registry.Decode(context.Background(), qr)
	if len(results) == 0 {
		t.Fatal("expected results")
	}
	found := false
	for _, result := range results {
		if result.Provider == "telebirr" && result.Ref == "CHQ1234567" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("telebirr result not found: %+v", results)
	}
}
