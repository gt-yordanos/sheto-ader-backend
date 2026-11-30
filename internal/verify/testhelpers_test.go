package verify

import (
	"context"
	"database/sql"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type fakeStore struct {
	mu             sync.Mutex
	byClient       map[uuid.UUID]Verification
	byID           map[uuid.UUID]Verification
	claims         map[string]ClaimOwner
	claimCalls     int
	securityEvents []SecurityEvent
	settings       BusinessSettings
	saved          []SavedAccount
	rejections     int
	health         []string
	purged         int64
	candidates     []Verification
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		byClient: map[uuid.UUID]Verification{},
		byID:     map[uuid.UUID]Verification{},
		claims:   map[string]ClaimOwner{},
		settings: BusinessSettings{FreshnessMinutes: 120, RepaymentWindowHours: 48, ScanAlertThreshold: 5, UnverifiedPolicy: "manager"},
	}
}

func (f *fakeStore) FindByClient(_ context.Context, businessID uuid.UUID, clientID uuid.UUID) (Verification, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	v, ok := f.byClient[clientID]
	return v, ok && v.BusinessID == businessID, nil
}

func (f *fakeStore) FindByID(_ context.Context, businessID uuid.UUID, id uuid.UUID) (Verification, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	v, ok := f.byID[id]
	return v, ok && v.BusinessID == businessID, nil
}

func (f *fakeStore) Insert(_ context.Context, v Verification) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.byClient[v.ClientID] = v
	f.byID[v.ID] = v
	return nil
}

func (f *fakeStore) UpdateResult(_ context.Context, v Verification) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.byClient[v.ClientID] = v
	f.byID[v.ID] = v
	return nil
}

func (f *fakeStore) UpdateOverride(_ context.Context, id uuid.UUID, kind string, reason string, by uuid.UUID, at time.Time) (Verification, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	v, ok := f.byID[id]
	if !ok {
		return Verification{}, pgx.ErrNoRows
	}
	v.Outcome = "verified"
	v.PrimaryReason = sql.NullString{}
	v.OverrideKind = sql.NullString{String: kind, Valid: true}
	v.OverrideReason = sql.NullString{String: reason, Valid: true}
	v.OverrideBy = uuid.NullUUID{UUID: by, Valid: true}
	v.OverrideAt = sql.NullTime{Time: at, Valid: true}
	f.byID[id] = v
	f.byClient[v.ClientID] = v
	return v, nil
}

func (f *fakeStore) BusinessSettings(_ context.Context, _ uuid.UUID) (BusinessSettings, error) {
	return f.settings, nil
}

func (f *fakeStore) SavedAccounts(_ context.Context, _ uuid.UUID, _ string) ([]SavedAccount, error) {
	return f.saved, nil
}

func (f *fakeStore) CountRejections(_ context.Context, _ uuid.UUID, _ uuid.UUID, _ time.Time) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.rejections, nil
}

func (f *fakeStore) InsertSecurityEvent(_ context.Context, event SecurityEvent) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.securityEvents = append(f.securityEvents, event)
	return nil
}

func (f *fakeStore) CheckClaim(_ context.Context, provider string, ref string, _ uuid.UUID) (ClaimOwner, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.claims[provider+"|"+ref], nil
}

func (f *fakeStore) Claim(_ context.Context, _ string, _ string, _ uuid.UUID, _ string, _ uuid.UUID) (ClaimResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.claimCalls++
	return ClaimResult{Won: true}, nil
}

func (f *fakeStore) ReverifyCandidates(_ context.Context, _ int) ([]Verification, error) {
	return f.candidates, nil
}

func (f *fakeStore) InsertProviderHealth(_ context.Context, variant string, _ bool, _ int, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.health = append(f.health, variant)
	return nil
}

func (f *fakeStore) PurgeRaw(_ context.Context, _ time.Time) (int64, error) {
	return f.purged, nil
}

type countingFetcher struct {
	mu       sync.Mutex
	calls    int
	response *FetchResult
	err      error
}

func (c *countingFetcher) Fetch(_ context.Context, _ *VariantInfo, _ map[string]string) (*FetchResult, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls++
	return c.response, c.err
}

func (c *countingFetcher) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.calls
}
