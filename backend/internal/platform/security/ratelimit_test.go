package security

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"
)

type fakeCounter struct {
	mu        sync.Mutex
	counts    map[string]int64
	available bool
}

func newFakeCounter(available bool) *fakeCounter {
	return &fakeCounter{counts: make(map[string]int64), available: available}
}

func (f *fakeCounter) Increment(_ context.Context, key string, _ time.Duration) (int64, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if !f.available {
		return 0, false
	}
	f.counts[key]++
	return f.counts[key], true
}

func (f *fakeCounter) Delete(_ context.Context, keys ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()

	for _, key := range keys {
		delete(f.counts, key)
	}
}

func newTestLimiter(available bool) (*Limiter, *fakeCounter) {
	counter := newFakeCounter(available)
	return NewLimiter(counter, slog.New(slog.NewTextHandler(io.Discard, nil))), counter
}

func TestRequestsWithinTheLimitAreAllowed(t *testing.T) {
	limiter, _ := newTestLimiter(true)
	rule := Rule{Limit: 3, Window: time.Minute}

	for attempt := 1; attempt <= 3; attempt++ {
		decision := limiter.Allow(t.Context(), "login:ip:203.0.113.1", rule)
		if !decision.Allowed {
			t.Fatalf("attempt %d was rejected while within the limit", attempt)
		}
		if want := 3 - attempt; decision.Remaining != want {
			t.Errorf("attempt %d remaining = %d, want %d", attempt, decision.Remaining, want)
		}
	}
}

func TestRequestsBeyondTheLimitAreRejected(t *testing.T) {
	limiter, _ := newTestLimiter(true)
	rule := Rule{Limit: 2, Window: time.Minute}

	for range 2 {
		limiter.Allow(t.Context(), "login:ip:203.0.113.2", rule)
	}

	decision := limiter.Allow(t.Context(), "login:ip:203.0.113.2", rule)
	if decision.Allowed {
		t.Fatal("a request beyond the limit was allowed")
	}
	if decision.RetryAfter != time.Minute {
		t.Errorf("RetryAfter = %v, want the window length", decision.RetryAfter)
	}
}

func TestLimitsAreIsolatedPerKey(t *testing.T) {
	limiter, _ := newTestLimiter(true)
	rule := Rule{Limit: 1, Window: time.Minute}

	limiter.Allow(t.Context(), "login:ip:203.0.113.3", rule)

	if decision := limiter.Allow(t.Context(), "login:ip:203.0.113.4", rule); !decision.Allowed {
		t.Error("a different key was rejected; counters are not isolated")
	}
}

func TestResetClearsTheCounter(t *testing.T) {
	limiter, _ := newTestLimiter(true)
	rule := Rule{Limit: 1, Window: time.Minute}

	limiter.Allow(t.Context(), "login:email:owner@example.com", rule)
	limiter.Reset(t.Context(), "login:email:owner@example.com")

	if decision := limiter.Allow(t.Context(), "login:email:owner@example.com", rule); !decision.Allowed {
		t.Error("the counter was not cleared by Reset")
	}
}

func TestLimitStillAppliesWhenTheSharedCounterIsUnavailable(t *testing.T) {
	limiter, _ := newTestLimiter(false)
	rule := Rule{Limit: 2, Window: time.Minute}

	for attempt := 1; attempt <= 2; attempt++ {
		if decision := limiter.Allow(t.Context(), "login:ip:203.0.113.5", rule); !decision.Allowed {
			t.Fatalf("attempt %d rejected while within the in-process limit", attempt)
		}
	}

	if decision := limiter.Allow(t.Context(), "login:ip:203.0.113.5", rule); decision.Allowed {
		t.Error("the in-process fallback did not enforce the limit when the shared counter was down")
	}
}

func TestZeroLimitDisablesTheRule(t *testing.T) {
	limiter, _ := newTestLimiter(true)

	for range 50 {
		if decision := limiter.Allow(t.Context(), "anything", Rule{Limit: 0, Window: time.Minute}); !decision.Allowed {
			t.Fatal("a zero limit rejected a request; it should disable the rule")
		}
	}
}

func TestConcurrentCallersShareTheFallbackCounter(t *testing.T) {
	limiter, _ := newTestLimiter(false)
	rule := Rule{Limit: 100, Window: time.Minute}

	var wg sync.WaitGroup
	for range 200 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			limiter.Allow(context.Background(), "concurrent", rule)
		}()
	}
	wg.Wait()

	if decision := limiter.Allow(context.Background(), "concurrent", rule); decision.Allowed {
		t.Error("200 concurrent attempts did not exhaust a limit of 100")
	}
}
