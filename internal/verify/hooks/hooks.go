package hooks

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"sync"
)

type Result struct {
	Provider string
	Variant  string
	Ref      string
	Params   map[string]string
	Score    int
}

type Decoder interface {
	Name() string
	Providers() []string
	Decode(ctx context.Context, raw string) (Result, bool)
}

type FuncDecoder struct {
	DecoderName  string
	ProviderList []string
	DecodeFunc   func(ctx context.Context, raw string) (Result, bool)
}

func (d FuncDecoder) Name() string { return d.DecoderName }

func (d FuncDecoder) Providers() []string { return d.ProviderList }

func (d FuncDecoder) Decode(ctx context.Context, raw string) (Result, bool) {
	if d.DecodeFunc == nil {
		return Result{}, false
	}
	return d.DecodeFunc(ctx, raw)
}

type Registry struct {
	mu       sync.RWMutex
	decoders []Decoder
}

func NewRegistry() *Registry { return &Registry{} }

func DefaultRegistry() *Registry {
	registry := NewRegistry()
	registry.Register(URLDecoder{})
	registry.Register(TelebirrQRDecoder{})
	registry.Register(DashenQRDecoder{})
	return registry
}

func (r *Registry) Register(decoder Decoder) {
	if decoder == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.decoders = append(r.decoders, decoder)
}

func (r *Registry) Decode(ctx context.Context, raw string) []Result {
	r.mu.RLock()
	decoders := append([]Decoder(nil), r.decoders...)
	r.mu.RUnlock()
	results := make([]Result, 0, len(decoders))
	for _, decoder := range decoders {
		result, ok := decoder.Decode(ctx, raw)
		if !ok || result.Ref == "" {
			continue
		}
		result.Provider = strings.ToLower(strings.TrimSpace(result.Provider))
		result.Variant = strings.ToLower(strings.TrimSpace(result.Variant))
		results = append(results, result)
	}
	return results
}

type URLDecoder struct{}

func (URLDecoder) Name() string { return "url" }

func (URLDecoder) Providers() []string { return nil }

func (URLDecoder) Decode(_ context.Context, raw string) (Result, bool) {
	value := strings.TrimSpace(raw)
	if !strings.Contains(value, "://") {
		value = "https://" + value
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil {
		return Result{}, false
	}
	path := strings.Trim(parsed.EscapedPath(), "/")
	if path == "" {
		return Result{}, false
	}
	parts := strings.Split(path, "/")
	ref, err := url.PathUnescape(parts[len(parts)-1])
	if err != nil || len(ref) < 4 || len(ref) > 128 {
		return Result{}, false
	}
	result := Result{
		Ref:    ref,
		Score:  10,
		Params: map[string]string{},
	}
	if len(parts) > 1 {
		result.Params["receipt_id"] = ref
	}
	return result, true
}

type TelebirrQRDecoder struct{}

func (TelebirrQRDecoder) Name() string { return "telebirr_qr" }

func (TelebirrQRDecoder) Providers() []string { return []string{"telebirr"} }

func (TelebirrQRDecoder) Decode(_ context.Context, raw string) (Result, bool) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return Result{}, false
	}
	decoded, err := base64.StdEncoding.DecodeString(value)
	if err != nil {
		return Result{}, false
	}
	hexValue := string(decoded)
	if len(hexValue) < 10 || len(hexValue)%2 != 0 || !telebirrHexPattern.MatchString(hexValue) {
		return Result{}, false
	}
	payload, err := hex.DecodeString(hexValue)
	if err != nil {
		return Result{}, false
	}
	if len(payload) < 4 {
		return Result{}, false
	}
	body := payload[:len(payload)-2]
	crc := uint16(payload[len(payload)-2])<<8 | uint16(payload[len(payload)-1])
	if crc16CCITTFALSE(body) != crc {
		return Result{}, false
	}
	ref, ok := telebirrTxnNumber(body)
	if !ok {
		return Result{}, false
	}
	return Result{
		Provider: "telebirr",
		Variant:  "telebirr.current",
		Ref:      ref,
		Params:   map[string]string{"txn_no": ref},
		Score:    40,
	}, true
}

func telebirrTxnNumber(payload []byte) (string, bool) {
	for offset := 0; offset < len(payload); {
		tag := payload[offset]
		offset++
		length, next, ok := tlvLength(payload, offset)
		if !ok || next+length > len(payload) {
			return "", false
		}
		value := payload[next : next+length]
		offset = next + length
		if tag != 0x81 {
			continue
		}
		ref, ok := nestedTLVASCII(value, 0x00)
		if !ok || !telebirrTxnPattern.MatchString(ref) {
			return "", false
		}
		return ref, true
	}
	return "", false
}

func tlvLength(payload []byte, offset int) (int, int, bool) {
	if offset >= len(payload) {
		return 0, 0, false
	}
	first := payload[offset]
	offset++
	if first&0x80 == 0 {
		return int(first), offset, true
	}
	count := int(first & 0x7F)
	if count == 0 || count > 2 || offset+count > len(payload) {
		return 0, 0, false
	}
	length := 0
	for i := 0; i < count; i++ {
		length = length<<8 | int(payload[offset+i])
	}
	return length, offset + count, true
}

func nestedTLVASCII(payload []byte, wanted byte) (string, bool) {
	for offset := 0; offset < len(payload); {
		tag := payload[offset]
		offset++
		length, next, ok := tlvLength(payload, offset)
		if !ok || next+length > len(payload) {
			return "", false
		}
		value := payload[next : next+length]
		offset = next + length
		if tag == wanted {
			return string(value), true
		}
	}
	return "", false
}

func crc16CCITTFALSE(data []byte) uint16 {
	var crc uint16 = 0xFFFF
	for _, b := range data {
		crc ^= uint16(b) << 8
		for i := 0; i < 8; i++ {
			if crc&0x8000 != 0 {
				crc = (crc << 1) ^ 0x1021
			} else {
				crc <<= 1
			}
		}
	}
	return crc
}

var (
	telebirrHexPattern = regexp.MustCompile(`^[0-9A-Fa-f]+$`)
	telebirrTxnPattern = regexp.MustCompile(`^[A-Z]{2,3}[A-Z0-9]{7,8}$`)
)

func TelebirrQRHex(payload []byte) string {
	return fmt.Sprintf("%X", payload)
}
