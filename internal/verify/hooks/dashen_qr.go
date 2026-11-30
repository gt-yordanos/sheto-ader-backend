package hooks

import (
	"context"
	"encoding/hex"
	"regexp"
	"strings"
)

const (
	dashenQRPrefix  = "superappreceipt_"
	dashenQRKeyHex  = "a6ad5615fdcc45f1bc8ec322c3db1943"
	dashenQRMaxMain = 256
	dashenQRPayload = 32
	dashenQRBody    = 65
)

var (
	dashenQRFTRefPattern = regexp.MustCompile(`^[A-Z0-9]{16}$`)
	dashenQRHexPattern   = regexp.MustCompile(`^[0-9a-fA-F]+$`)
	dashenQRWhitespace   = regexp.MustCompile(`\s+`)
)

type DashenQRDecoder struct{}

func (DashenQRDecoder) Name() string { return "dashen_qr" }

func (DashenQRDecoder) Providers() []string { return []string{"dashen"} }

func (DashenQRDecoder) Decode(_ context.Context, raw string) (Result, bool) {
	if len(raw) > dashenQRMaxMain*4 {
		return Result{}, false
	}
	value := dashenQRWhitespace.ReplaceAllString(raw, "")
	if value == "" || len(value) > dashenQRMaxMain || !strings.HasPrefix(value, dashenQRPrefix) {
		return Result{}, false
	}
	body := value[len(dashenQRPrefix):]
	if len(body) != dashenQRBody || body[dashenQRPayload] != '.' {
		return Result{}, false
	}
	payload := body[:dashenQRPayload]
	trailing := body[dashenQRPayload+1:]
	if len(trailing) != dashenQRPayload || !dashenQRHexPattern.MatchString(payload) || !dashenQRHexPattern.MatchString(trailing) {
		return Result{}, false
	}
	payloadBytes, err := hex.DecodeString(payload)
	if err != nil || len(payloadBytes) != 16 {
		return Result{}, false
	}
	keyBytes, err := hex.DecodeString(dashenQRKeyHex)
	if err != nil || len(keyBytes) != len(payloadBytes) {
		return Result{}, false
	}
	decoded := make([]byte, len(payloadBytes))
	for i := range payloadBytes {
		decoded[i] = payloadBytes[i] ^ keyBytes[i]
	}
	ref := strings.ToUpper(string(decoded))
	if !dashenQRFTRefPattern.MatchString(ref) {
		return Result{}, false
	}
	return Result{
		Provider: "dashen",
		Variant:  "dashen.current",
		Ref:      ref,
		Params:   map[string]string{"ft_ref": ref},
		Score:    40,
	}, true
}

func dashenQRToken(reference string, trailing string) string {
	ref := strings.ToUpper(reference)
	keyBytes, _ := hex.DecodeString(dashenQRKeyHex)
	if len(ref) != 16 {
		return ""
	}
	payload := make([]byte, 16)
	for i := 0; i < 16; i++ {
		payload[i] = ref[i] ^ keyBytes[i]
	}
	return dashenQRPrefix + hex.EncodeToString(payload) + "." + trailing
}
