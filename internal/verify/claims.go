package verify

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type claimDB interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

type ClaimOwner struct {
	Exists       bool
	BusinessID   uuid.UUID
	Purpose      string
	RefID        uuid.UUID
	ClaimedAt    time.Time
	SameBusiness bool
}

type ClaimResult struct {
	Won   bool
	Owner ClaimOwner
}

func CheckClaim(ctx context.Context, db claimDB, provider string, ref string, businessID uuid.UUID) (ClaimOwner, error) {
	if db == nil || strings.TrimSpace(provider) == "" || strings.TrimSpace(ref) == "" {
		return ClaimOwner{}, errors.New("invalid claim lookup")
	}
	var owner ClaimOwner
	err := db.QueryRow(ctx, `
		SELECT business_id, purpose, ref_id, claimed_at
		FROM receipt_claims
		WHERE provider = $1 AND ref_canonical = $2`, provider, ref).
		Scan(&owner.BusinessID, &owner.Purpose, &owner.RefID, &owner.ClaimedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return ClaimOwner{}, nil
	}
	if err != nil {
		return ClaimOwner{}, err
	}
	owner.Exists = true
	owner.SameBusiness = owner.BusinessID == businessID
	return owner, nil
}

func Claim(ctx context.Context, db claimDB, provider string, ref string, businessID uuid.UUID, purpose string, refID uuid.UUID) (ClaimResult, error) {
	if db == nil || strings.TrimSpace(provider) == "" || strings.TrimSpace(ref) == "" {
		return ClaimResult{}, errors.New("invalid claim")
	}
	if businessID == uuid.Nil || refID == uuid.Nil || !validPurpose(purpose) {
		return ClaimResult{}, errors.New("invalid claim")
	}
	tag, err := db.Exec(ctx, `
		INSERT INTO receipt_claims (provider, ref_canonical, business_id, purpose, ref_id)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (provider, ref_canonical) DO NOTHING`,
		provider, ref, businessID, purpose, refID)
	if err != nil {
		return ClaimResult{}, err
	}
	if tag.RowsAffected() == 1 {
		return ClaimResult{Won: true, Owner: ClaimOwner{
			Exists:       true,
			BusinessID:   businessID,
			Purpose:      purpose,
			RefID:        refID,
			ClaimedAt:    time.Now().UTC(),
			SameBusiness: true,
		}}, nil
	}
	owner, err := CheckClaim(ctx, db, provider, ref, businessID)
	if err != nil {
		return ClaimResult{}, err
	}
	return ClaimResult{Owner: owner}, nil
}

func validPurpose(purpose string) bool {
	switch purpose {
	case "sale", "credit_payment", "subscription":
		return true
	default:
		return false
	}
}
