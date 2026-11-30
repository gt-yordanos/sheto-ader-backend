package verify

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type fakeClaimDB struct {
	mu     sync.Mutex
	claims map[string]ClaimOwner
}

func newFakeClaimDB() *fakeClaimDB {
	return &fakeClaimDB{claims: make(map[string]ClaimOwner)}
}

func (f *fakeClaimDB) Exec(_ context.Context, _ string, args ...any) (pgconn.CommandTag, error) {
	provider, _ := args[0].(string)
	ref, _ := args[1].(string)
	businessID, _ := args[2].(uuid.UUID)
	purpose, _ := args[3].(string)
	refID, _ := args[4].(uuid.UUID)
	f.mu.Lock()
	defer f.mu.Unlock()
	key := provider + "|" + ref
	if _, exists := f.claims[key]; exists {
		return pgconn.NewCommandTag("INSERT 0 0"), nil
	}
	f.claims[key] = ClaimOwner{
		Exists:       true,
		BusinessID:   businessID,
		Purpose:      purpose,
		RefID:        refID,
		ClaimedAt:    time.Now().UTC(),
		SameBusiness: true,
	}
	return pgconn.NewCommandTag("INSERT 0 1"), nil
}

func (f *fakeClaimDB) QueryRow(_ context.Context, _ string, args ...any) pgx.Row {
	provider, _ := args[0].(string)
	ref, _ := args[1].(string)
	return &fakeClaimRow{db: f, key: provider + "|" + ref}
}

type fakeClaimRow struct {
	db  *fakeClaimDB
	key string
}

func (r *fakeClaimRow) Scan(dest ...any) error {
	r.db.mu.Lock()
	owner, ok := r.db.claims[r.key]
	r.db.mu.Unlock()
	if !ok {
		return pgx.ErrNoRows
	}
	values := []any{owner.BusinessID, owner.Purpose, owner.RefID, owner.ClaimedAt}
	if len(dest) != len(values) {
		return fmt.Errorf("scan destination count mismatch")
	}
	for i, target := range dest {
		switch pointer := target.(type) {
		case *uuid.UUID:
			*pointer = values[i].(uuid.UUID)
		case *string:
			*pointer = values[i].(string)
		case *time.Time:
			*pointer = values[i].(time.Time)
		default:
			return fmt.Errorf("unsupported scan target %T", target)
		}
	}
	return nil
}

func TestClaimRaceAllowsOneWinner(t *testing.T) {
	db := newFakeClaimDB()
	const workers = 16
	results := make(chan ClaimResult, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			result, err := Claim(context.Background(), db, "testbank", "fHCx12345678901234",
				uuid.New(), "sale", uuid.New())
			if err != nil {
				t.Errorf("claim: %v", err)
				return
			}
			results <- result
		}(i)
	}
	wg.Wait()
	close(results)
	winners := 0
	for result := range results {
		if result.Won {
			winners++
		}
	}
	if winners != 1 {
		t.Fatalf("winners = %d, want 1", winners)
	}
}

func TestCheckClaimClassifiesOwner(t *testing.T) {
	db := newFakeClaimDB()
	businessID := uuid.New()
	refID := uuid.New()
	if _, err := Claim(context.Background(), db, "testbank", "ref-1", businessID, "sale", refID); err != nil {
		t.Fatalf("claim: %v", err)
	}
	owner, err := CheckClaim(context.Background(), db, "testbank", "ref-1", businessID)
	if err != nil || !owner.Exists || !owner.SameBusiness || owner.RefID != refID {
		t.Fatalf("owner = %+v, err = %v", owner, err)
	}
	owner, err = CheckClaim(context.Background(), db, "testbank", "ref-1", uuid.New())
	if err != nil || !owner.Exists || owner.SameBusiness {
		t.Fatalf("other owner = %+v, err = %v", owner, err)
	}
	owner, err = CheckClaim(context.Background(), db, "testbank", "missing", businessID)
	if err != nil || owner.Exists {
		t.Fatalf("missing owner = %+v, err = %v", owner, err)
	}
}
