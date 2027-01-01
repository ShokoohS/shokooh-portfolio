package github

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/config"
)

type memoryCache struct {
	mu      sync.Mutex
	entries map[string][]byte
}

func newMemoryCache() *memoryCache {
	return &memoryCache{entries: make(map[string][]byte)}
}

func (c *memoryCache) GetJSON(_ context.Context, key string, target any) bool {
	c.mu.Lock()
	defer c.mu.Unlock()

	raw, found := c.entries[key]
	if !found {
		return false
	}
	return json.Unmarshal(raw, target) == nil
}

func (c *memoryCache) SetJSON(_ context.Context, key string, value any, _ time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()

	encoded, err := json.Marshal(value)
	if err != nil {
		return
	}
	c.entries[key] = encoded
}

func (c *memoryCache) InvalidatePrefix(_ context.Context, prefix string) {
	c.mu.Lock()
	defer c.mu.Unlock()

	for key := range c.entries {
		if len(key) >= len(prefix) && key[:len(prefix)] == prefix {
			delete(c.entries, key)
		}
	}
}

func (c *memoryCache) forget(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.entries, key)
}

const samplePayload = `[
  {"name":"shokooh-portfolio","full_name":"ShokoohS/shokooh-portfolio",
   "description":"A portfolio platform","html_url":"https://github.com/ShokoohS/shokooh-portfolio",
   "homepage":null,"language":"Go","stargazers_count":12,"forks_count":3,
   "topics":["go","portfolio"],"fork":false,"archived":false,"private":false,
   "pushed_at":"2027-01-01T10:00:00Z"},
  {"name":"private-thing","full_name":"ShokoohS/private-thing","description":null,
   "html_url":"https://github.com/ShokoohS/private-thing","homepage":null,"language":null,
   "stargazers_count":99,"forks_count":0,"topics":null,"fork":false,"archived":false,
   "private":true,"pushed_at":"2027-01-01T09:00:00Z"},
  {"name":"older","full_name":"ShokoohS/older","description":"Older work",
   "html_url":"https://github.com/ShokoohS/older","homepage":"https://example.com",
   "language":"C#","stargazers_count":12,"forks_count":1,"topics":[],"fork":true,
   "archived":true,"private":false,"pushed_at":"2026-06-01T10:00:00Z"}
]`

func newClient(t *testing.T, handler http.HandlerFunc, cache Cache) (*Client, *httptest.Server) {
	t.Helper()

	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)

	client := NewClient(config.GitHub{Username: "ShokoohS", CacheTTL: time.Hour},
		cache, slog.New(slog.NewTextHandler(io.Discard, nil)))
	client.baseURL = server.URL

	return client, server
}

func TestRepositoriesAreFetchedFilteredAndSorted(t *testing.T) {
	client, _ := newClient(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Accept"); got != "application/vnd.github+json" {
			t.Errorf("Accept = %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(samplePayload))
	}, newMemoryCache())

	response, err := client.Repositories(t.Context())
	if err != nil {
		t.Fatalf("Repositories failed: %v", err)
	}

	if len(response.Repositories) != 2 {
		t.Fatalf("repositories = %d, want 2 with the private one excluded", len(response.Repositories))
	}
	if response.Repositories[0].Name != "shokooh-portfolio" {
		t.Errorf("the first repository is %q; equal stars should break ties by recency",
			response.Repositories[0].Name)
	}
	if response.Repositories[0].Stars != 12 {
		t.Errorf("stars = %d, want 12", response.Repositories[0].Stars)
	}
	if response.Repositories[1].Language != "C#" {
		t.Errorf("language = %q, want C#", response.Repositories[1].Language)
	}
	if response.Repositories[1].Topics == nil {
		t.Error("a null topics field became nil rather than an empty slice")
	}
	if response.Stale || response.Degraded {
		t.Error("a successful fetch was marked stale or degraded")
	}
}

func TestSecondCallIsServedFromCache(t *testing.T) {
	var calls int
	client, _ := newClient(t, func(w http.ResponseWriter, _ *http.Request) {
		calls++
		_, _ = w.Write([]byte(samplePayload))
	}, newMemoryCache())

	if _, err := client.Repositories(t.Context()); err != nil {
		t.Fatalf("first call failed: %v", err)
	}
	if _, err := client.Repositories(t.Context()); err != nil {
		t.Fatalf("second call failed: %v", err)
	}

	if calls != 1 {
		t.Errorf("GitHub was called %d times, want 1", calls)
	}
}

func TestStaleDataIsServedWhenGitHubFails(t *testing.T) {
	cache := newMemoryCache()
	var failing bool

	client, _ := newClient(t, func(w http.ResponseWriter, _ *http.Request) {
		if failing {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte(samplePayload))
	}, cache)

	if _, err := client.Repositories(t.Context()); err != nil {
		t.Fatalf("priming the cache failed: %v", err)
	}

	cache.forget(cacheKey)
	failing = true

	response, err := client.Repositories(t.Context())
	if err != nil {
		t.Fatalf("Repositories returned an error instead of degrading: %v", err)
	}
	if !response.Stale {
		t.Error("the response is not marked stale")
	}
	if len(response.Repositories) != 2 {
		t.Errorf("stale response carries %d repositories, want 2", len(response.Repositories))
	}
}

func TestEmptyResultWhenGitHubFailsAndNothingIsCached(t *testing.T) {
	client, _ := newClient(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}, newMemoryCache())

	response, err := client.Repositories(t.Context())
	if err != nil {
		t.Fatalf("Repositories returned an error instead of degrading: %v", err)
	}
	if !response.Degraded {
		t.Error("the response is not marked degraded")
	}
	if response.Repositories == nil {
		t.Error("repositories is nil rather than an empty slice")
	}
	if len(response.Repositories) != 0 {
		t.Errorf("repositories = %d, want 0", len(response.Repositories))
	}
}

func TestMalformedResponseDegradesRatherThanFailing(t *testing.T) {
	client, _ := newClient(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("not json at all"))
	}, newMemoryCache())

	response, err := client.Repositories(t.Context())
	if err != nil {
		t.Fatalf("Repositories failed: %v", err)
	}
	if !response.Degraded {
		t.Error("a malformed response did not degrade")
	}
}

func TestTokenIsSentWhenConfiguredAndOmittedOtherwise(t *testing.T) {
	var seen string
	handler := func(w http.ResponseWriter, r *http.Request) {
		seen = r.Header.Get("Authorization")
		_, _ = w.Write([]byte("[]"))
	}

	anonymous, server := newClient(t, handler, newMemoryCache())
	if _, err := anonymous.Repositories(t.Context()); err != nil {
		t.Fatalf("anonymous call failed: %v", err)
	}
	if seen != "" {
		t.Errorf("Authorization = %q, want no header without a token", seen)
	}

	authorised := NewClient(
		config.GitHub{Username: "ShokoohS", Token: "secret-token", CacheTTL: time.Hour},
		newMemoryCache(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	authorised.baseURL = server.URL

	if _, err := authorised.Repositories(t.Context()); err != nil {
		t.Fatalf("authorised call failed: %v", err)
	}
	if seen != "Bearer secret-token" {
		t.Errorf("Authorization = %q, want a bearer token", seen)
	}
}

func TestDisabledWithoutAUsername(t *testing.T) {
	client := NewClient(config.GitHub{}, newMemoryCache(),
		slog.New(slog.NewTextHandler(io.Discard, nil)))

	if client.Enabled() {
		t.Error("the client reports enabled without a username")
	}
	if _, err := client.Repositories(t.Context()); !errors.Is(err, ErrNotConfigured) {
		t.Errorf("error = %v, want ErrNotConfigured", err)
	}
}
