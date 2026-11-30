package identity

import "testing"

func TestNormalizePhone(t *testing.T) {
	tests := map[string]string{
		"+251912345678":       "+251912345678",
		"251912345678":        "+251912345678",
		"0912345678":          "+251912345678",
		"912345678":           "+251912345678",
		"091-234-5678":        "+251912345678",
		"  +251 7 1234 5678 ": "+251712345678",
	}

	for input, want := range tests {
		got, err := NormalizePhone(input)
		if err != nil {
			t.Fatalf("NormalizePhone(%q) error = %v", input, err)
		}
		if got != want {
			t.Fatalf("NormalizePhone(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestNormalizePhoneRejectsInvalid(t *testing.T) {
	inputs := []string{"", "123", "+251312345678", "+25191234567", "+2519123456789", "abc"}
	for _, input := range inputs {
		if _, err := NormalizePhone(input); err == nil {
			t.Fatalf("NormalizePhone(%q) unexpectedly succeeded", input)
		}
	}
}
