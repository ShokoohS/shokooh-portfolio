package security

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

type Counter interface {
	Increment(ctx context.Context, key string, ttl time.Duration) (int64, bool)
	Delete(ctx context.Context, keys ...string)
}

type Decision struct {
	Allowed    bool
	Remaining  int
	RetryAfter time.Duration
}

type Rule struct {
	Limit  int
	Window time.Duration
}

type Limiter struct {
	counter  Counter
	fallback *memoryCounter
	log      *slog.Logger
}

func NewLimiter(counter Counter, log *slog.Logger) *Limiter {
	return &Limiter{
		counter:  counter,
		fallback: newMemoryCounter(),
		log:      log,
	}
}

func (l *Limiter) Allow(ctx context.Context, key string, rule Rule) Decision {
	if rule.Limit <= 0 {
		return Decision{Allowed: true}
	}

	count, ok := l.counter.Increment(ctx, "rl:"+key, rule.Window)
	if !ok {
		l.log.Warn("rate limiter falling back to in-process counters",
			slog.String("key", key))
		count = l.fallback.increment(key, rule.Window)
	}

	if count > int64(rule.Limit) {
		return Decision{Allowed: false, RetryAfter: rule.Window}
	}
	return Decision{Allowed: true, Remaining: rule.Limit - int(count)}
}

func (l *Limiter) Reset(ctx context.Context, key string) {
	l.counter.Delete(ctx, "rl:"+key)
	l.fallback.reset(key)
}

type memoryWindow struct {
	count     int64
	expiresAt time.Time
}

type memoryCounter struct {
	mu      sync.Mutex
	windows map[string]memoryWindow
}

func newMemoryCounter() *memoryCounter {
	return &memoryCounter{windows: make(map[string]memoryWindow)}
}

func (m *memoryCounter) increment(key string, window time.Duration) int64 {
	now := time.Now()

	m.mu.Lock()
	defer m.mu.Unlock()

	m.evictExpired(now)

	entry, found := m.windows[key]
	if !found || now.After(entry.expiresAt) {
		entry = memoryWindow{count: 0, expiresAt: now.Add(window)}
	}
	entry.count++
	m.windows[key] = entry

	return entry.count
}

func (m *memoryCounter) reset(key string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.windows, key)
}

func (m *memoryCounter) evictExpired(now time.Time) {
	if len(m.windows) < 1024 {
		return
	}
	for key, entry := range m.windows {
		if now.After(entry.expiresAt) {
			delete(m.windows, key)
		}
	}
}
