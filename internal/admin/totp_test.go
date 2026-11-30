package admin

import (
	"testing"
	"time"
)

func TestTOTPCodeRFCVector(t *testing.T) {
	secret := "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"
	got, err := totpCode(secret, time.Unix(59, 0).UTC())
	if err != nil {
		t.Fatalf("totpCode: %v", err)
	}
	if got != "287082" {
		t.Fatalf("got %s, want 287082", got)
	}
}

func TestTOTPVerifyWindow(t *testing.T) {
	secret, err := newTOTPSecret()
	if err != nil {
		t.Fatalf("newTOTPSecret: %v", err)
	}
	now := time.Unix(1_700_000_000, 0).UTC()
	code, err := totpCode(secret, now)
	if err != nil {
		t.Fatalf("totpCode: %v", err)
	}
	if !verifyTOTP(secret, code, now) {
		t.Fatal("current code rejected")
	}
	previous, _ := totpCode(secret, now.Add(-30*time.Second))
	if !verifyTOTP(secret, previous, now) {
		t.Fatal("previous code rejected")
	}
	wrong := "000000"
	if code == wrong {
		wrong = "999999"
	}
	if verifyTOTP(secret, wrong, now) {
		t.Fatal("invalid code accepted")
	}
}

func TestAdminSecretEncryption(t *testing.T) {
	key := deriveAdminKey("test-encryption-key")
	encrypted, err := encryptAdminSecret(key, "super-secret-value")
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	plain, err := decryptAdminSecret(key, encrypted)
	if err != nil {
		t.Fatalf("decrypt: %v", err)
	}
	if plain != "super-secret-value" {
		t.Fatalf("got %q", plain)
	}
}
