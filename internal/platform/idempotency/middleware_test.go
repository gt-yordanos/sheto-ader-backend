package idempotency

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shetoader/backend/internal/platform/config"
	"github.com/shetoader/backend/internal/platform/middleware"
)

func newTestStore(t *testing.T) (*Store, *pgxpool.Pool) {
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
	if _, err := pool.Exec(ctx, `TRUNCATE idempotency_keys RESTART IDENTITY CASCADE`); err != nil {
		t.Fatalf("clean database: %v", err)
	}
	t.Cleanup(pool.Close)
	return NewStore(pool), pool
}

func newTestRouter(store *Store, calls *atomic.Int64) *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(
		middleware.RequestID(),
		Middleware(store, func(*gin.Context) (uuid.UUID, bool) { return uuid.Nil, false }),
	)
	router.POST("/test", func(c *gin.Context) {
		calls.Add(1)
		c.JSON(http.StatusCreated, gin.H{"ok": true})
	})
	return router
}

func perform(router *gin.Engine, key string, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPost, "/test", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Idempotency-Key", key)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	return recorder
}

func TestIdempotencyReplayAndMismatch(t *testing.T) {
	store, _ := newTestStore(t)
	calls := &atomic.Int64{}
	router := newTestRouter(store, calls)

	first := perform(router, "one", `{"b":2,"a":1}`)
	if first.Code != http.StatusCreated {
		t.Fatalf("first status = %d, want 201", first.Code)
	}
	replay := perform(router, "one", `{"a":1,"b":2}`)
	if replay.Code != http.StatusCreated {
		t.Fatalf("replay status = %d, want 201", replay.Code)
	}
	if replay.Header().Get("Idempotent-Replayed") != "true" {
		t.Fatal("expected Idempotent-Replayed header")
	}
	if replay.Body.String() != first.Body.String() {
		t.Fatalf("replay body = %s, want %s", replay.Body.String(), first.Body.String())
	}
	if calls.Load() != 1 {
		t.Fatalf("handler calls = %d, want 1", calls.Load())
	}

	mismatch := perform(router, "one", `{"a":9}`)
	if mismatch.Code != http.StatusUnprocessableEntity {
		t.Fatalf("mismatch status = %d, want 422", mismatch.Code)
	}
}

func TestIdempotencyInProgress(t *testing.T) {
	store, pool := newTestStore(t)
	calls := &atomic.Int64{}
	router := newTestRouter(store, calls)
	body := `{"ok":true}`
	hash, err := HashRequest([]byte(body))
	if err != nil {
		t.Fatalf("HashRequest error = %v", err)
	}
	_, err = pool.Exec(context.Background(), `
		INSERT INTO idempotency_keys (scope_id, key, endpoint, request_hash, state)
		VALUES ($1, $2, $3, $4, $5)
	`, uuid.Nil, "/test:busy", "/test", hash, StateInProgress)
	if err != nil {
		t.Fatalf("seed idempotency key: %v", err)
	}

	recorder := perform(router, "busy", body)
	if recorder.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409", recorder.Code)
	}
	if recorder.Header().Get("Retry-After") != "1" {
		t.Fatal("expected Retry-After header")
	}
	if calls.Load() != 0 {
		t.Fatalf("handler calls = %d, want 0", calls.Load())
	}
}

func TestIdempotencyConcurrentCreatesRunOnce(t *testing.T) {
	store, pool := newTestStore(t)
	calls := &atomic.Int64{}
	router := newTestRouter(store, calls)

	var waitGroup sync.WaitGroup
	for index := 0; index < 50; index++ {
		waitGroup.Add(1)
		go func() {
			defer waitGroup.Done()
			perform(router, "concurrent", `{"run":1}`)
		}()
	}
	waitGroup.Wait()

	if calls.Load() != 1 {
		t.Fatalf("handler calls = %d, want 1", calls.Load())
	}
	var count int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM idempotency_keys`).Scan(&count); err != nil {
		t.Fatalf("count idempotency keys: %v", err)
	}
	if count != 1 {
		t.Fatalf("idempotency rows = %d, want 1", count)
	}
}
