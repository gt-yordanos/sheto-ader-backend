package verify

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrSecretNotFound = errors.New("secret not found")

type SecretResolver interface {
	Resolve(ctx context.Context, provider string, name string) (string, error)
}

type StaticSecretResolver map[string]string

func (s StaticSecretResolver) Resolve(_ context.Context, provider string, name string) (string, error) {
	if value, ok := s[provider+"."+name]; ok {
		return value, nil
	}
	return "", ErrSecretNotFound
}

type DBSecretResolver struct {
	pool  *pgxpool.Pool
	key   []byte
	mu    sync.RWMutex
	cache map[string]cachedSecret
	ttl   time.Duration
}

type cachedSecret struct {
	value     string
	expiresAt time.Time
}

func NewDBSecretResolver(pool *pgxpool.Pool, key string) *DBSecretResolver {
	return &DBSecretResolver{
		pool:  pool,
		key:   deriveKey(key),
		cache: make(map[string]cachedSecret),
		ttl:   5 * time.Minute,
	}
}

func (r *DBSecretResolver) Resolve(ctx context.Context, provider string, name string) (string, error) {
	cacheKey := provider + "." + name
	now := time.Now()
	r.mu.RLock()
	item, ok := r.cache[cacheKey]
	r.mu.RUnlock()
	if ok && now.Before(item.expiresAt) {
		return item.value, nil
	}
	var encrypted []byte
	err := r.pool.QueryRow(ctx, `
		SELECT value_enc FROM provider_secrets
		WHERE provider_code = $1 AND name = $2`, provider, name).Scan(&encrypted)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrSecretNotFound
	}
	if err != nil {
		return "", fmt.Errorf("secret lookup failed")
	}
	plaintext, err := decryptSecret(r.key, encrypted)
	if err != nil {
		return "", fmt.Errorf("secret decrypt failed")
	}
	value := string(plaintext)
	r.mu.Lock()
	r.cache[cacheKey] = cachedSecret{value: value, expiresAt: now.Add(r.ttl)}
	r.mu.Unlock()
	return value, nil
}

func deriveKey(raw string) []byte {
	value := strings.TrimSpace(raw)
	if decoded, err := base64.StdEncoding.DecodeString(value); err == nil && len(decoded) == 32 {
		return decoded
	}
	if decoded, err := base64.RawURLEncoding.DecodeString(value); err == nil && len(decoded) == 32 {
		return decoded
	}
	if decoded, err := hex.DecodeString(value); err == nil && len(decoded) == 32 {
		return decoded
	}
	sum := sha256.Sum256([]byte(value))
	return sum[:]
}

func decryptSecret(key []byte, payload []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(payload) < gcm.NonceSize() {
		return nil, errors.New("short secret payload")
	}
	return gcm.Open(nil, payload[:gcm.NonceSize()], payload[gcm.NonceSize():], nil)
}

func resolveHeaders(ctx context.Context, resolver SecretResolver, provider string, headers map[string]string) (map[string]string, error) {
	resolved := make(map[string]string, len(headers))
	for key, value := range headers {
		if strings.HasPrefix(value, "$secret.") {
			if resolver == nil {
				return nil, fmt.Errorf("secret resolver not configured")
			}
			name := strings.TrimPrefix(value, "$secret.")
			secret, err := resolver.Resolve(ctx, provider, name)
			if err != nil {
				return nil, fmt.Errorf("secret resolution failed for %s", name)
			}
			resolved[key] = secret
			continue
		}
		resolved[key] = value
	}
	return resolved, nil
}
