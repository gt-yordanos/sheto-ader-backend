package ratelimit

import (
	"sync"
	"time"
)

type Limiter interface {
	Allow(key string) (bool, time.Duration)
}

type window struct {
	count    int
	resetAt  time.Time
	lastSeen time.Time
}

type InMemory struct {
	limit  int
	window time.Duration

	mu      sync.Mutex
	entries map[string]*window
	lastGC  time.Time
}

func NewInMemory(limit int, windowSize time.Duration) *InMemory {
	if limit <= 0 {
		limit = 1
	}
	if windowSize <= 0 {
		windowSize = time.Minute
	}
	return &InMemory{
		limit:   limit,
		window:  windowSize,
		entries: make(map[string]*window),
		lastGC:  time.Now(),
	}
}

func (l *InMemory) Allow(key string) (bool, time.Duration) {
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()

	l.collect(now)
	entry, ok := l.entries[key]
	if !ok || now.After(entry.resetAt) {
		entry = &window{resetAt: now.Add(l.window)}
		l.entries[key] = entry
	}
	entry.lastSeen = now
	if entry.count >= l.limit {
		return false, time.Until(entry.resetAt)
	}
	entry.count++
	return true, 0
}

func (l *InMemory) collect(now time.Time) {
	if now.Sub(l.lastGC) < l.window {
		return
	}
	for key, entry := range l.entries {
		if now.After(entry.lastSeen.Add(l.window)) {
			delete(l.entries, key)
		}
	}
	l.lastGC = now
}
