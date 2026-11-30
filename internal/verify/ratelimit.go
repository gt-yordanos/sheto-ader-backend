package verify

import (
	"sync"
	"time"

	"github.com/google/uuid"
)

type verifyLimiter struct {
	mu     sync.Mutex
	limit  int
	window time.Duration
	hits   map[uuid.UUID][]time.Time
}

func newVerifyLimiter(limit int, window time.Duration) *verifyLimiter {
	if limit <= 0 {
		limit = 30
	}
	if window <= 0 {
		window = time.Minute
	}
	return &verifyLimiter{limit: limit, window: window, hits: make(map[uuid.UUID][]time.Time)}
}

func (l *verifyLimiter) Allow(userID uuid.UUID) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	cutoff := now.Add(-l.window)
	recent := make([]time.Time, 0, l.limit)
	for _, at := range l.hits[userID] {
		if at.After(cutoff) {
			recent = append(recent, at)
		}
	}
	if len(recent) >= l.limit {
		l.hits[userID] = recent
		return false
	}
	l.hits[userID] = append(recent, now)
	if len(l.hits) > 10000 {
		for id, times := range l.hits {
			if len(times) == 0 || times[len(times)-1].Before(cutoff) {
				delete(l.hits, id)
			}
		}
	}
	return true
}
