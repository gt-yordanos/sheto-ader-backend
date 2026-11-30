package admin

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

const (
	TokenAccess    = "admin_access"
	TokenRefresh   = "admin_refresh"
	TokenSetup     = "admin_totp_setup"
	TokenChallenge = "admin_totp_challenge"
	TokenStepUp    = "admin_stepup"
)

type Principal struct {
	ID   uuid.UUID
	Role string
}

type claims struct {
	Role      string `json:"role"`
	TokenType string `json:"typ"`
	jwt.RegisteredClaims
}

type tokenManager struct {
	privateKey ed25519.PrivateKey
	publicKey  ed25519.PublicKey
	issuer     string
}

func newTokenManager(privatePEM string, publicPEM string) (*tokenManager, error) {
	privateKey, err := parsePrivateKey(privatePEM)
	if err != nil {
		return nil, fmt.Errorf("admin jwt private key: %w", err)
	}
	publicKey, err := parsePublicKey(publicPEM)
	if err != nil {
		return nil, fmt.Errorf("admin jwt public key: %w", err)
	}
	if !privateKey.Public().(ed25519.PublicKey).Equal(publicKey) {
		return nil, errors.New("admin jwt keys do not match")
	}
	return &tokenManager{privateKey: privateKey, publicKey: publicKey, issuer: "sheto-ader-admin"}, nil
}

func (m *tokenManager) issue(id uuid.UUID, role string, tokenType string, ttl time.Duration) (string, time.Time, error) {
	now := time.Now().UTC()
	expiresAt := now.Add(ttl)
	value := jwt.NewWithClaims(jwt.SigningMethodEdDSA, claims{
		Role:      role,
		TokenType: tokenType,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    m.issuer,
			Subject:   id.String(),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(expiresAt),
		},
	})
	raw, err := value.SignedString(m.privateKey)
	return raw, expiresAt, err
}

func (m *tokenManager) parse(raw string, expectedType string) (Principal, error) {
	parsed := &claims{}
	parser := jwt.NewParser(
		jwt.WithValidMethods([]string{jwt.SigningMethodEdDSA.Alg()}),
		jwt.WithIssuer(m.issuer),
		jwt.WithExpirationRequired(),
	)
	if _, err := parser.ParseWithClaims(raw, parsed, func(*jwt.Token) (any, error) {
		return m.publicKey, nil
	}); err != nil {
		return Principal{}, err
	}
	if parsed.TokenType != expectedType {
		return Principal{}, errors.New("invalid admin token type")
	}
	id, err := uuid.Parse(parsed.Subject)
	if err != nil {
		return Principal{}, err
	}
	return Principal{ID: id, Role: parsed.Role}, nil
}

func newRefreshToken() (string, []byte, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", nil, err
	}
	raw := base64.RawURLEncoding.EncodeToString(buf)
	sum := sha256.Sum256([]byte(raw))
	return raw, sum[:], nil
}

func hashRefreshToken(raw string) []byte {
	sum := sha256.Sum256([]byte(raw))
	return sum[:]
}

func parsePrivateKey(value string) (ed25519.PrivateKey, error) {
	data, err := pemValue(value)
	if err != nil {
		return nil, err
	}
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, errors.New("invalid PEM data")
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	key, ok := parsed.(ed25519.PrivateKey)
	if !ok {
		return nil, errors.New("key is not Ed25519")
	}
	return key, nil
}

func parsePublicKey(value string) (ed25519.PublicKey, error) {
	data, err := pemValue(value)
	if err != nil {
		return nil, err
	}
	block, _ := pem.Decode(data)
	if block == nil {
		return nil, errors.New("invalid PEM data")
	}
	parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	key, ok := parsed.(ed25519.PublicKey)
	if !ok {
		return nil, errors.New("key is not Ed25519")
	}
	return key, nil
}

func pemValue(value string) ([]byte, error) {
	if data, err := os.ReadFile(value); err == nil {
		return data, nil
	}
	data := []byte(value)
	if block, _ := pem.Decode(data); block == nil {
		return nil, errors.New("value is neither a PEM file path nor PEM data")
	}
	return data, nil
}
