package verify

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shetoader/backend/internal/identity"
	"github.com/shetoader/backend/internal/platform/apierror"
)

type bankFetcher interface {
	Fetch(ctx context.Context, variant *VariantInfo, params map[string]string) (*FetchResult, error)
}

type verificationStore interface {
	FindByClient(ctx context.Context, businessID uuid.UUID, clientID uuid.UUID) (Verification, bool, error)
	FindByID(ctx context.Context, businessID uuid.UUID, id uuid.UUID) (Verification, bool, error)
	Insert(ctx context.Context, v Verification) error
	UpdateResult(ctx context.Context, v Verification) error
	UpdateOverride(ctx context.Context, id uuid.UUID, kind string, reason string, by uuid.UUID, at time.Time) (Verification, error)
	BusinessSettings(ctx context.Context, businessID uuid.UUID) (BusinessSettings, error)
	SavedAccounts(ctx context.Context, businessID uuid.UUID, provider string) ([]SavedAccount, error)
	CountRejections(ctx context.Context, businessID uuid.UUID, userID uuid.UUID, since time.Time) (int, error)
	InsertSecurityEvent(ctx context.Context, event SecurityEvent) error
	CheckClaim(ctx context.Context, provider string, ref string, businessID uuid.UUID) (ClaimOwner, error)
	ReverifyCandidates(ctx context.Context, limit int) ([]Verification, error)
	InsertProviderHealth(ctx context.Context, variant string, ok bool, latency int, errorCode string) error
	PurgeRaw(ctx context.Context, cutoff time.Time) (int64, error)
}

type Service struct {
	pool     *pgxpool.Pool
	cfg      Config
	store    verificationStore
	registry *Registry
	detector *Detector
	fetcher  bankFetcher
	limiter  *verifyLimiter
	cache    *resultCache
}

func NewService(pool *pgxpool.Pool, cfg Config) (*Service, error) {
	resolver := NewDBSecretResolver(pool, cfg.DataEncryptionKey)
	fetcher, err := NewFetcher(FetchOptions{
		ProxyURL:        cfg.ETProxyURL,
		Resolver:        resolver,
		MaxBodyBytes:    cfg.MaxBodyBytes,
		PDFMaxBodyBytes: cfg.PDFMaxBodyBytes,
	})
	if err != nil {
		return nil, err
	}
	return &Service{
		pool:     pool,
		cfg:      cfg,
		store:    NewStore(pool),
		registry: NewRegistry(pool, cfg),
		detector: NewDetector(nil),
		fetcher:  fetcher,
		limiter:  newVerifyLimiter(cfg.RateRequests, cfg.RateWindow),
		cache:    newResultCache(512),
	}, nil
}

func (s *Service) Start(ctx context.Context) error {
	return s.registry.Start(ctx)
}

func (s *Service) Create(ctx context.Context, principal identity.Principal, request CreateVerificationRequest, requestHash []byte) (VerificationResponse, error) {
	if request.ClientID == uuid.Nil || !validContext(request.Context) || !validSource(request.Source) {
		return VerificationResponse{}, apierror.Validation("invalid verification request", map[string]string{"field": "request"})
	}
	if !s.limiter.Allow(principal.UserID) {
		return VerificationResponse{}, apierror.New(http.StatusTooManyRequests, "RATE_LIMITED", "Too many verification attempts", nil, nil)
	}
	existing, found, err := s.store.FindByClient(ctx, principal.BusinessID, request.ClientID)
	if err != nil {
		return VerificationResponse{}, err
	}
	if found {
		if string(existing.RequestHash) == string(requestHash) {
			return toResponse(existing), nil
		}
		return VerificationResponse{}, apierror.New(http.StatusConflict, "IDEMPOTENCY_MISMATCH", "client_id was used with a different request", nil, nil)
	}
	now := time.Now().UTC()
	fingerprint := inputFingerprint(request.Source, request.Text)
	verification := Verification{
		ID:          uuid.New(),
		BusinessID:  principal.BusinessID,
		UserID:      principal.UserID,
		ClientID:    request.ClientID,
		Context:     request.Context,
		Source:      request.Source,
		Outcome:     "pending",
		InputFP:     fingerprint[:],
		Checks:      []byte(`{}`),
		RequestHash: append([]byte(nil), requestHash...),
		CreatedAt:   now,
	}
	if principal.DeviceID != uuid.Nil {
		verification.DeviceID = uuid.NullUUID{UUID: principal.DeviceID, Valid: true}
	}
	if imageHash, err := hex.DecodeString(request.ImageHash); err == nil && len(imageHash) <= 64 {
		verification.ImageHash = imageHash
	}
	if err := s.store.Insert(ctx, verification); err != nil {
		return VerificationResponse{}, err
	}
	processCtx := ctx
	cancel := func() {}
	if s.cfg.SyncBudget > 0 {
		processCtx, cancel = context.WithTimeout(ctx, s.cfg.SyncBudget)
	}
	defer cancel()
	s.process(processCtx, &verification, request)
	if errors.Is(processCtx.Err(), context.DeadlineExceeded) {
		verification.Outcome = "pending"
		if err := s.store.UpdateResult(ctx, verification); err != nil {
			return VerificationResponse{}, err
		}
		return toResponse(verification), nil
	}
	if err := s.store.UpdateResult(ctx, verification); err != nil {
		return VerificationResponse{}, err
	}
	return toResponse(verification), nil
}

func (s *Service) Get(ctx context.Context, businessID uuid.UUID, id uuid.UUID) (VerificationResponse, error) {
	verification, found, err := s.store.FindByID(ctx, businessID, id)
	if err != nil {
		return VerificationResponse{}, err
	}
	if !found {
		return VerificationResponse{}, apierror.NotFound("Verification not found")
	}
	return toResponse(verification), nil
}

func inputFingerprint(source string, text string) [32]byte {
	return sha256.Sum256([]byte(source + "\n" + normalizeText(text)))
}

func validContext(value string) bool {
	switch value {
	case "sale", "credit_payment", "subscription":
		return true
	default:
		return false
	}
}

func validSource(value string) bool {
	switch value {
	case "qr", "ocr", "link", "manual":
		return true
	default:
		return false
	}
}

func toResponse(v Verification) VerificationResponse {
	checks := map[string]any{}
	rawMin := map[string]any{}
	_ = json.Unmarshal(v.Checks, &checks)
	_ = json.Unmarshal(v.RawMin, &rawMin)
	delete(checks, "__input")
	response := VerificationResponse{
		ID:                 v.ID.String(),
		ClientID:           v.ClientID.String(),
		Context:            v.Context,
		Source:             v.Source,
		Outcome:            v.Outcome,
		Checks:             checks,
		AmountSantim:       nullInt(v.AmountSantim),
		PayerName:          nullText(v.PayerName),
		PayerAcctMasked:    nullText(v.PayerAcctMasked),
		ReceiverName:       nullText(v.ReceiverName),
		ReceiverAcctMasked: nullText(v.ReceiverAcctMasked),
		ReceiptTime:        nullTime(v.ReceiptTime),
		TimePrecision:      nullText(v.TimePrecision),
		ConfigVersion:      nullInt(v.ConfigVersion),
		RawMin:             rawMin,
		NeedsInput:         needsInputFromChecks(checks),
		Message:            stringFromChecks(checks, "message"),
		OverrideKind:       nullText(v.OverrideKind),
		OverrideAt:         nullTime(v.OverrideAt),
		CreatedAt:          v.CreatedAt.UTC().Format(time.RFC3339),
		HTTPStatus:         http.StatusOK,
	}
	if v.Provider.Valid {
		response.Provider = v.Provider.String
	}
	if v.Variant.Valid {
		response.Variant = v.Variant.String
	}
	if v.PrimaryReason.Valid {
		response.PrimaryReason = v.PrimaryReason.String
	}
	if v.ReceiverMatch.Valid {
		response.ReceiverMatch = v.ReceiverMatch.String
	}
	if v.Currency.Valid {
		response.Currency = v.Currency.String
	}
	if v.Outcome == "pending" {
		response.HTTPStatus = http.StatusAccepted
	}
	return response
}

func needsInputFromChecks(checks map[string]any) []string {
	value, ok := checks["needs_input"].([]any)
	if !ok {
		return nil
	}
	result := make([]string, 0, len(value))
	for _, item := range value {
		if text, ok := item.(string); ok {
			result = append(result, text)
		}
	}
	return result
}

func stringFromChecks(checks map[string]any, key string) string {
	if value, ok := checks[key].(string); ok {
		return value
	}
	return ""
}
