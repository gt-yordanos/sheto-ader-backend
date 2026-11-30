package syncx

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	StatusApplied   = "applied"
	StatusDuplicate = "duplicate"
	StatusConflict  = "conflict"
	StatusRejected  = "rejected"
)

var (
	ErrConflict = errors.New("sync conflict")
	ErrRejected = errors.New("sync rejected")
)

type ApplyFunc func(ctx context.Context, businessID uuid.UUID, item PushItem) error

type Service struct {
	store    *Store
	mu       sync.RWMutex
	handlers map[string]ApplyFunc
}

func NewService(db *pgxpool.Pool) *Service {
	return &Service{store: NewStore(db), handlers: make(map[string]ApplyFunc)}
}

func (s *Service) Register(entity string, apply ApplyFunc) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.handlers[strings.ToLower(strings.TrimSpace(entity))] = apply
}

func (s *Service) Push(ctx context.Context, businessID uuid.UUID, items []PushItem) ([]ItemResult, error) {
	results := make([]ItemResult, 0, len(items))
	for _, item := range items {
		results = append(results, s.pushItem(ctx, businessID, item))
	}
	return results, nil
}

func (s *Service) pushItem(ctx context.Context, businessID uuid.UUID, item PushItem) ItemResult {
	result := ItemResult{ID: item.ID, Status: StatusRejected}
	entity := strings.ToLower(strings.TrimSpace(item.Entity))
	if item.ID == uuid.Nil || entity == "" || len(entity) > 64 || !validOp(item.Op) || !json.Valid(item.Payload) {
		result.Message = "invalid sync item"
		return result
	}
	entityID := item.EntityID
	if entityID == uuid.Nil {
		entityID = item.ID
	}

	exists, err := s.store.Exists(ctx, businessID, entity, entityID)
	if err != nil {
		result.Message = "lookup failed"
		return result
	}
	if item.Op == "create" && exists {
		result.Status = StatusDuplicate
		return result
	}
	if item.Op != "create" && !exists {
		result.Status = StatusConflict
		result.Message = "item does not exist"
		return result
	}

	s.mu.RLock()
	apply := s.handlers[entity]
	s.mu.RUnlock()
	if apply != nil {
		if err := apply(ctx, businessID, item); err != nil {
			if errors.Is(err, ErrConflict) {
				result.Status = StatusConflict
			}
			result.Message = err.Error()
			return result
		}
	}

	seq, err := s.store.Append(ctx, businessID, entity, entityID, item.Op)
	if err != nil {
		result.Message = "change log append failed"
		return result
	}
	result.Status = StatusApplied
	result.Seq = seq
	return result
}

func (s *Service) Pull(ctx context.Context, businessID uuid.UUID, cursor int64, limit int) (PullResponse, error) {
	if cursor < 0 {
		cursor = 0
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	changes, err := s.store.Pull(ctx, businessID, cursor, limit)
	if err != nil {
		return PullResponse{}, err
	}
	nextCursor := cursor
	if len(changes) > 0 {
		nextCursor = changes[len(changes)-1].Seq
	}
	return PullResponse{Changes: changes, NextCursor: nextCursor}, nil
}

func validOp(op string) bool {
	switch op {
	case "create", "update", "delete":
		return true
	default:
		return false
	}
}
