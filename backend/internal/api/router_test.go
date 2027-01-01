package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/config"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/httpx"
)

type stubPinger struct{ err error }

func (s stubPinger) Ping(context.Context) error { return s.err }

func newTestRouter(t *testing.T, health *httpx.Health) http.Handler {
	t.Helper()
	t.Setenv("APP_ENV", "development")

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("loading test configuration failed: %v", err)
	}

	return NewRouter(Dependencies{
		Config: cfg,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Health: health,
	})
}

func TestLiveAlwaysReportsOK(t *testing.T) {
	router := newTestRouter(t, httpx.NewHealth("test").Require("postgres", stubPinger{err: errors.New("down")}))

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/live", http.NoBody))

	if rec.Code != http.StatusOK {
		t.Errorf("GET /live = %d, want 200 even when a dependency is down", rec.Code)
	}
}

func TestReadyFailsWhenCriticalDependencyIsDown(t *testing.T) {
	router := newTestRouter(t, httpx.NewHealth("test").Require("postgres", stubPinger{err: errors.New("connection refused")}))

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/ready", http.NoBody))

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("GET /ready = %d, want 503", rec.Code)
	}

	var body struct {
		Status     string                       `json:"status"`
		Components map[string]map[string]string `json:"components"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decoding readiness body failed: %v", err)
	}
	if body.Status != "unavailable" {
		t.Errorf("status = %q, want \"unavailable\"", body.Status)
	}
	if got := body.Components["postgres"]["status"]; got != "down" {
		t.Errorf("postgres status = %q, want \"down\"", got)
	}
}

func TestReadyStaysServableWhenOptionalDependencyIsDown(t *testing.T) {
	health := httpx.NewHealth("test").
		Require("postgres", stubPinger{}).
		Optional("redis", stubPinger{err: errors.New("connection refused")})
	router := newTestRouter(t, health)

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/ready", http.NoBody))

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /ready = %d, want 200 when only Redis is down", rec.Code)
	}

	var body struct {
		Status     string                       `json:"status"`
		Components map[string]map[string]string `json:"components"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decoding readiness body failed: %v", err)
	}
	if body.Status != "degraded" {
		t.Errorf("status = %q, want \"degraded\"", body.Status)
	}
	if got := body.Components["redis"]["status"]; got != "degraded" {
		t.Errorf("redis status = %q, want \"degraded\"", got)
	}
}

func TestUnknownRouteReturnsProblemDetails(t *testing.T) {
	router := newTestRouter(t, httpx.NewHealth("test"))

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/does-not-exist", http.NoBody))

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/problem+json" {
		t.Errorf("Content-Type = %q, want application/problem+json", got)
	}

	var problem httpx.Problem
	if err := json.NewDecoder(rec.Body).Decode(&problem); err != nil {
		t.Fatalf("decoding problem body failed: %v", err)
	}
	if problem.Status != http.StatusNotFound {
		t.Errorf("problem.Status = %d, want 404", problem.Status)
	}
	if problem.Instance != "/api/v1/does-not-exist" {
		t.Errorf("problem.Instance = %q, want the request path", problem.Instance)
	}
	if problem.TraceID == "" {
		t.Error("problem.TraceID is empty; responses must be traceable")
	}
}

func TestRequestIDIsEchoedAndSanitised(t *testing.T) {
	router := newTestRouter(t, httpx.NewHealth("test"))

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/live", http.NoBody)
	req.Header.Set("X-Request-Id", "trace-123")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if got := rec.Header().Get("X-Request-Id"); got != "trace-123" {
		t.Errorf("X-Request-Id = %q, want the caller-supplied value", got)
	}

	req = httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/live", http.NoBody)
	req.Header.Set("X-Request-Id", "bad\r\nInjected: header")
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if got := rec.Header().Get("X-Request-Id"); got == "bad\r\nInjected: header" {
		t.Error("a request id containing CRLF was echoed back verbatim")
	}
	if rec.Header().Get("Injected") != "" {
		t.Error("header injection through X-Request-Id succeeded")
	}
}

func TestSecurityHeadersArePresent(t *testing.T) {
	router := newTestRouter(t, httpx.NewHealth("test"))

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/live", http.NoBody))

	for header, want := range map[string]string{
		"X-Content-Type-Options": "nosniff",
		"X-Frame-Options":        "DENY",
		"Referrer-Policy":        "strict-origin-when-cross-origin",
	} {
		if got := rec.Header().Get(header); got != want {
			t.Errorf("%s = %q, want %q", header, got, want)
		}
	}
}

func TestPanicIsRecoveredAsProblemDetails(t *testing.T) {
	t.Setenv("APP_ENV", "development")
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("loading test configuration failed: %v", err)
	}

	router := NewRouter(Dependencies{
		Config: cfg,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Health: httpx.NewHealth("test"),
	})

	mux, ok := router.(interface {
		Get(pattern string, h http.HandlerFunc)
		ServeHTTP(http.ResponseWriter, *http.Request)
	})
	if !ok {
		t.Fatal("router does not expose route registration")
	}
	mux.Get("/boom", func(http.ResponseWriter, *http.Request) { panic("boom") })

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/boom", http.NoBody))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/problem+json" {
		t.Errorf("Content-Type = %q, want application/problem+json", got)
	}

	var problem httpx.Problem
	if err := json.NewDecoder(rec.Body).Decode(&problem); err != nil {
		t.Fatalf("decoding problem body failed: %v", err)
	}
	if problem.Detail == "" {
		t.Error("panic response has no detail")
	}
	body := rec.Body.String()
	if containsAny(body, "goroutine", "runtime.", ".go:") {
		t.Error("panic response leaked a stack trace to the client")
	}
}

func containsAny(haystack string, needles ...string) bool {
	for _, n := range needles {
		for i := 0; i+len(n) <= len(haystack); i++ {
			if haystack[i:i+len(n)] == n {
				return true
			}
		}
	}
	return false
}

type stubMounter struct{}

func (stubMounter) Routes() http.Handler {
	r := chi.NewRouter()
	r.Post("/login", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTeapot)
	})
	return r
}

func TestAdminRoutesAreMountedWhenIdentityIsSupplied(t *testing.T) {
	t.Setenv("APP_ENV", "development")
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("loading test configuration failed: %v", err)
	}

	router := NewRouter(Dependencies{
		Config:   cfg,
		Logger:   slog.New(slog.NewTextHandler(io.Discard, nil)),
		Health:   httpx.NewHealth("test"),
		Identity: stubMounter{},
	})

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/admin/auth/login", http.NoBody))

	if rec.Code != http.StatusTeapot {
		t.Errorf("POST /api/v1/admin/auth/login = %d, want the mounted handler's 418", rec.Code)
	}
}

func TestAdminRoutesAreAbsentWithoutIdentity(t *testing.T) {
	router := newTestRouter(t, httpx.NewHealth("test"))

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/admin/auth/login", http.NoBody))

	if rec.Code != http.StatusNotFound {
		t.Errorf("POST /api/v1/admin/auth/login without an identity module = %d, want 404", rec.Code)
	}
}
