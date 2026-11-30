package identity

import "testing"

func TestPasswordHashVerify(t *testing.T) {
	hash, err := HashPassword("str0ng-pass")
	if err != nil {
		t.Fatalf("HashPassword error = %v", err)
	}
	if !VerifyPassword(hash, "str0ng-pass") {
		t.Fatal("expected password to verify")
	}
	if VerifyPassword(hash, "wrong-pass") {
		t.Fatal("expected wrong password to fail")
	}
}

func TestValidatePassword(t *testing.T) {
	if err := ValidatePassword("short"); err == nil {
		t.Fatal("expected short password error")
	}
	if err := ValidatePassword("12345678"); err == nil {
		t.Fatal("expected numeric password error")
	}
	if err := ValidatePassword("long-enough"); err != nil {
		t.Fatalf("unexpected error = %v", err)
	}
}
