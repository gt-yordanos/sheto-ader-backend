package identity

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

type TokenConfig struct {
	AccessTTL  time.Duration
	RefreshTTL time.Duration
	ReuseGrace time.Duration
	Issuer     string
}

type Principal struct {
	UserID     uuid.UUID
	BusinessID uuid.UUID
	DeviceID   uuid.UUID
	Role       string
}

type accessClaims struct {
	UserID     string `json:"sub"`
	BusinessID string `json:"business_id"`
	DeviceID   string `json:"device_id"`
	Role       string `json:"role"`
	TokenType  string `json:"typ"`
	jwt.RegisteredClaims
}

type TokenManager struct {
	privateKey ed25519.PrivateKey
	publicKey  ed25519.PublicKey
	cfg        TokenConfig
}

func NewTokenManager(privatePEM string, publicPEM string, cfg TokenConfig) (*TokenManager, error) {
	privateKey, err := parseEd25519PrivateKey(privatePEM)
	if err != nil {
		return nil, fmt.Errorf("load jwt private key: %w", err)
	}
	publicKey, err := parseEd25519PublicKey(publicPEM)
	if err != nil {
		return nil, fmt.Errorf("load jwt public key: %w", err)
	}
	if !privateKey.Public().(ed25519.PublicKey).Equal(publicKey) {
		return nil, errors.New("jwt keys do not match")
	}
	if cfg.Issuer == "" {
		cfg.Issuer = "sheto-ader"
	}
	return &TokenManager{privateKey: privateKey, publicKey: publicKey, cfg: cfg}, nil
}

func (m *TokenManager) IssueAccess(principal Principal) (string, time.Time, error) {
	now := time.Now().UTC()
	expiresAt := now.Add(m.cfg.AccessTTL)
	claims := accessClaims{
		UserID:     principal.UserID.String(),
		BusinessID: principal.BusinessID.String(),
		DeviceID:   principal.DeviceID.String(),
		Role:       principal.Role,
		TokenType:  "access",
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:    m.cfg.Issuer,
			Subject:   principal.UserID.String(),
			IssuedAt:  jwt.NewNumericDate(now),
			ExpiresAt: jwt.NewNumericDate(expiresAt),
		},
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodEdDSA, claims).SignedString(m.privateKey)
	return token, expiresAt, err
}

func (m *TokenManager) ParseAccess(tokenString string) (Principal, error) {
	claims := &accessClaims{}
	parser := jwt.NewParser(
		jwt.WithValidMethods([]string{jwt.SigningMethodEdDSA.Alg()}),
		jwt.WithIssuer(m.cfg.Issuer),
		jwt.WithExpirationRequired(),
	)
	if _, err := parser.ParseWithClaims(tokenString, claims, func(*jwt.Token) (any, error) {
		return m.publicKey, nil
	}); err != nil {
		return Principal{}, err
	}
	if claims.TokenType != "access" {
		return Principal{}, errors.New("invalid token type")
	}
	userID, err := uuid.Parse(claims.UserID)
	if err != nil {
		return Principal{}, err
	}
	businessID, err := uuid.Parse(claims.BusinessID)
	if err != nil {
		return Principal{}, err
	}
	deviceID, err := uuid.Parse(claims.DeviceID)
	if err != nil {
		return Principal{}, err
	}
	return Principal{UserID: userID, BusinessID: businessID, DeviceID: deviceID, Role: claims.Role}, nil
}

func (m *TokenManager) NewRefresh() (raw string, hash []byte, expiresAt time.Time, err error) {
	buf := make([]byte, 32)
	if _, err = rand.Read(buf); err != nil {
		return "", nil, time.Time{}, fmt.Errorf("generate refresh token: %w", err)
	}
	raw = base64.RawURLEncoding.EncodeToString(buf)
	hash = HashRefreshToken(raw)
	expiresAt = time.Now().UTC().Add(m.cfg.RefreshTTL)
	return raw, hash, expiresAt, nil
}

func HashRefreshToken(raw string) []byte {
	sum := sha256.Sum256([]byte(raw))
	return sum[:]
}

func parseEd25519PrivateKey(value string) (ed25519.PrivateKey, error) {
	blockValue, err := readPEMValue(value)
	if err != nil {
		return nil, err
	}
	block, _ := pem.Decode(blockValue)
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

func parseEd25519PublicKey(value string) (ed25519.PublicKey, error) {
	blockValue, err := readPEMValue(value)
	if err != nil {
		return nil, err
	}
	block, _ := pem.Decode(blockValue)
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

func readPEMValue(value string) ([]byte, error) {
	if data, err := os.ReadFile(value); err == nil {
		return data, nil
	}
	data := []byte(value)
	if block, _ := pem.Decode(data); block == nil {
		return nil, errors.New("value is neither a PEM file path nor PEM data")
	}
	return data, nil
}
