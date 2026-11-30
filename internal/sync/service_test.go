package syncx

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shetoader/backend/internal/platform/config"
)

func newTestService(t *testing.T) (*Service, *pgxpool.Pool, uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	pool, err := pgxpool.New(ctx, cfg.DatabaseURL)
	if err != nil {
		t.Fatalf("create pool: %v", err)
	}
	if err := pool.Ping(ctx); err != nil {
		t.Fatalf("ping database: %v", err)
	}
	if _, err := pool.Exec(ctx, `TRUNCATE businesses, change_log CASCADE`); err != nil {
		t.Fatalf("clean database: %v", err)
	}
	businessID, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("generate business id: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO businesses (id, name, type) VALUES ($1, $2, $3)`, businessID, "Sync Shop", "shop"); err != nil {
		t.Fatalf("insert business: %v", err)
	}
	t.Cleanup(pool.Close)
	return NewService(pool), pool, businessID
}

func item(entityID uuid.UUID, op string) PushItem {
	payload, _ := json.Marshal(map[string]string{"value": op})
	return PushItem{
		ID:       entityID,
		Entity:   "sale",
		EntityID: entityID,
		Op:       op,
		Payload:  payload,
	}
}

func TestPushAndPullUseSeqCursor(t *testing.T) {
	service, pool, businessID := newTestService(t)
	ctx := context.Background()
	entityID, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("generate entity id: %v", err)
	}

	results, err := service.Push(ctx, businessID, []PushItem{item(entityID, "create")})
	if err != nil {
		t.Fatalf("Push error = %v", err)
	}
	if len(results) != 1 || results[0].Status != StatusApplied {
		t.Fatalf("create result = %+v, want applied", results)
	}
	createdSeq := results[0].Seq

	results, err = service.Push(ctx, businessID, []PushItem{item(entityID, "create")})
	if err != nil {
		t.Fatalf("Push duplicate error = %v", err)
	}
	if results[0].Status != StatusDuplicate {
		t.Fatalf("duplicate result = %+v, want duplicate", results[0])
	}

	results, err = service.Push(ctx, businessID, []PushItem{item(entityID, "update")})
	if err != nil {
		t.Fatalf("Push update error = %v", err)
	}
	if results[0].Status != StatusApplied || results[0].Seq <= createdSeq {
		t.Fatalf("update result = %+v, want new applied seq", results[0])
	}

	missingID, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("generate missing id: %v", err)
	}
	results, err = service.Push(ctx, businessID, []PushItem{item(missingID, "update")})
	if err != nil {
		t.Fatalf("Push conflicting update error = %v", err)
	}
	if results[0].Status != StatusConflict {
		t.Fatalf("conflict result = %+v, want conflict", results[0])
	}

	invalid := item(entityID, "delete")
	invalid.Op = "unknown"
	results, err = service.Push(ctx, businessID, []PushItem{invalid})
	if err != nil {
		t.Fatalf("Push invalid error = %v", err)
	}
	if results[0].Status != StatusRejected {
		t.Fatalf("invalid result = %+v, want rejected", results[0])
	}

	pull, err := service.Pull(ctx, businessID, 0, 10)
	if err != nil {
		t.Fatalf("Pull error = %v", err)
	}
	if len(pull.Changes) != 2 {
		t.Fatalf("changes = %d, want 2", len(pull.Changes))
	}
	if pull.NextCursor <= createdSeq {
		t.Fatalf("next cursor = %d, want greater than %d", pull.NextCursor, createdSeq)
	}

	next, err := service.Pull(ctx, businessID, pull.NextCursor, 10)
	if err != nil {
		t.Fatalf("Pull next error = %v", err)
	}
	if len(next.Changes) != 0 {
		t.Fatalf("changes after cursor = %d, want 0", len(next.Changes))
	}
	if next.NextCursor != pull.NextCursor {
		t.Fatalf("next cursor = %d, want %d", next.NextCursor, pull.NextCursor)
	}

	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM change_log WHERE business_id = $1`, businessID).Scan(&count); err != nil {
		t.Fatalf("count change log: %v", err)
	}
	if count != 2 {
		t.Fatalf("change log rows = %d, want 2", count)
	}
}
