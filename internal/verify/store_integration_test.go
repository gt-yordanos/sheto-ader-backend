package verify

import (
	"context"
	"crypto/rand"
	"database/sql"
	"fmt"
	"math/big"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func deviceUUID(id uuid.UUID) uuid.NullUUID {
	return uuid.NullUUID{UUID: id, Valid: true}
}

func textValue(value string) sql.NullString {
	return sql.NullString{String: value, Valid: true}
}

func TestStoreAgainstPostgres(t *testing.T) {
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" || os.Getenv("VERIFY_DB_INTEGRATION") != "1" {
		t.Skip("set VERIFY_DB_INTEGRATION=1 to run against postgres")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer pool.Close()
	if err := pool.Ping(ctx); err != nil {
		t.Fatalf("ping: %v", err)
	}
	businessID := uuid.New()
	userID := uuid.New()
	deviceID := uuid.New()
	clientID := uuid.New()
	verificationID := uuid.New()
	claimRef := "claim-" + uuid.NewString()
	phone := "+2517" + randomDigits()
	if _, err := pool.Exec(ctx, `INSERT INTO businesses (id, name, type) VALUES ($1, 'verify test', 'shop') ON CONFLICT DO NOTHING`, businessID); err != nil {
		t.Fatalf("seed business: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO users (id, phone, password_hash, name) VALUES ($1, $2, 'test', 'Verify Test') ON CONFLICT DO NOTHING`, userID, phone); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO devices (id, user_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, deviceID, userID); err != nil {
		t.Fatalf("seed device: %v", err)
	}
	defer func() {
		_, _ = pool.Exec(ctx, `DELETE FROM verifications WHERE id=$1`, verificationID)
	}()
	store := NewStore(pool)
	verification := Verification{
		ID: verificationID, BusinessID: businessID, UserID: userID,
		DeviceID: deviceUUID(deviceID), ClientID: clientID,
		Context: "sale", Source: "qr", Outcome: "pending",
		Checks: []byte(`{}`), RequestHash: []byte("hash"), CreatedAt: time.Now().UTC(),
	}
	if err := store.Insert(ctx, verification); err != nil {
		t.Fatalf("insert: %v", err)
	}
	found, ok, err := store.FindByClient(ctx, businessID, clientID)
	if err != nil || !ok || found.ID != verificationID {
		t.Fatalf("find by client: %+v ok=%v err=%v", found, ok, err)
	}
	found, ok, err = store.FindByID(ctx, businessID, verificationID)
	if err != nil || !ok || found.Outcome != "pending" {
		t.Fatalf("find by id: %+v ok=%v err=%v", found, ok, err)
	}
	found.Outcome = "stale"
	found.PrimaryReason = textValue("stale")
	if err := store.UpdateResult(ctx, found); err != nil {
		t.Fatalf("update result: %v", err)
	}
	if _, err := store.BusinessSettings(ctx, businessID); err != nil {
		t.Fatalf("settings: %v", err)
	}
	if _, err := store.SavedAccounts(ctx, businessID, "testbank"); err != nil {
		t.Fatalf("saved accounts: %v", err)
	}
	if _, err := store.CountRejections(ctx, businessID, userID, time.Now().Add(-time.Hour)); err != nil {
		t.Fatalf("count rejections: %v", err)
	}
	if err := store.InsertSecurityEvent(ctx, SecurityEvent{
		ID: uuid.New(), BusinessID: businessID, UserID: userID, DeviceID: deviceUUID(deviceID),
		Kind: "verification_scan_abuse", Detail: map[string]any{"outcome": "stale"},
	}); err != nil {
		t.Fatalf("security event: %v", err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	result, err := Claim(ctx, tx, "testbank", claimRef, businessID, "sale", uuid.New())
	if err != nil || !result.Won {
		t.Fatalf("claim: %+v err=%v", result, err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}
	owner, err := store.CheckClaim(ctx, "testbank", claimRef, businessID)
	if err != nil || !owner.Exists || !owner.SameBusiness {
		t.Fatalf("check claim: %+v err=%v", owner, err)
	}
	if _, err := store.PurgeRaw(ctx, time.Now().UTC()); err != nil {
		t.Fatalf("purge: %v", err)
	}
}

func randomDigits() string {
	value, err := rand.Int(rand.Reader, big.NewInt(100000000))
	if err != nil {
		return "12345678"
	}
	return fmt.Sprintf("%08d", value.Int64())
}
