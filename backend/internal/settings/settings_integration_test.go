package settings_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/cache"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/httpx"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/testsupport"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/settings"
)

type harness struct {
	t      *testing.T
	public *httptest.Server
	admin  *httptest.Server
}

func newHarness(t *testing.T) *harness {
	t.Helper()

	pool := testsupport.Settings(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))

	module := settings.New(settings.Dependencies{
		Pool:   pool,
		Cache:  cache.NewNoop(),
		Logger: log,
	})

	wrap := func(handler http.Handler) *httptest.Server {
		server := httptest.NewServer(httpx.RequestID(httpx.WithLogger(log)(handler)))
		t.Cleanup(server.Close)
		return server
	}

	return &harness{t: t, public: wrap(module.PublicRoutes()), admin: wrap(module.AdminRoutes())}
}

func (h *harness) do(server *httptest.Server, method, path, body string) *http.Response {
	h.t.Helper()

	var reader io.Reader = http.NoBody
	if body != "" {
		reader = strings.NewReader(body)
	}

	req, err := http.NewRequestWithContext(h.t.Context(), method, server.URL+path, reader)
	if err != nil {
		h.t.Fatalf("building request failed: %v", err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Fatalf("%s %s failed: %v", method, path, err)
	}
	h.t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

func decode(t *testing.T, resp *http.Response, target any) {
	t.Helper()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("reading body failed: %v", err)
	}
	resp.Body = io.NopCloser(strings.NewReader(string(raw)))

	if err := json.Unmarshal(raw, target); err != nil {
		t.Fatalf("decoding body %q failed: %v", string(raw), err)
	}
}

func TestKnownSettingsAreStoredAndReadBack(t *testing.T) {
	h := newHarness(t)

	body := `{
      "site.title": "Shokooh Saboori",
      "site.contact_email": "hello@example.com",
      "site.social_links": {"github": "https://github.com/ShokoohS"},
      "features.blog_enabled": true,
      "analytics.retention_days": 180
    }`

	resp := h.do(h.admin, http.MethodPut, "/", body)
	if resp.StatusCode != http.StatusOK {
		var problem httpx.Problem
		decode(t, resp, &problem)
		t.Fatalf("update = %d (%v), want 200", resp.StatusCode, problem.Errors)
	}

	public := h.do(h.public, http.MethodGet, "/public", "")
	var payload struct {
		Data map[string]json.RawMessage `json:"data"`
	}
	decode(t, public, &payload)

	if string(payload.Data["site.title"]) != `"Shokooh Saboori"` {
		t.Errorf("site.title = %s", payload.Data["site.title"])
	}
	if _, present := payload.Data["analytics.retention_days"]; present {
		t.Error("a private setting was exposed on the public endpoint")
	}
}

func TestUnknownKeysAreRejected(t *testing.T) {
	h := newHarness(t)

	resp := h.do(h.admin, http.MethodPut, "/", `{"evil.key": "value"}`)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("an unknown key = %d, want 422", resp.StatusCode)
	}

	var problem httpx.Problem
	decode(t, resp, &problem)
	if len(problem.Errors) == 0 || problem.Errors[0].Code != "unknown_key" {
		t.Errorf("the rejection does not name the unknown key: %+v", problem.Errors)
	}
}

func TestValuesAreTypeChecked(t *testing.T) {
	h := newHarness(t)

	cases := map[string]string{
		"email is not an address":    `{"site.contact_email": "not-an-email"}`,
		"feature flag is not a bool": `{"features.blog_enabled": "yes"}`,
		"retention out of range":     `{"analytics.retention_days": 99999}`,
		"social link is not a url":   `{"site.social_links": {"github": "javascript:alert(1)"}}`,
		"locale is unsupported":      `{"locale.default": "de"}`,
	}

	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			if resp := h.do(h.admin, http.MethodPut, "/", body); resp.StatusCode != http.StatusUnprocessableEntity {
				t.Errorf("status = %d, want 422", resp.StatusCode)
			}
		})
	}
}

func TestUpdatingReplacesOnlyTheGivenKeys(t *testing.T) {
	h := newHarness(t)

	h.do(h.admin, http.MethodPut, "/", `{"site.title": "First", "site.description": "Kept"}`)
	h.do(h.admin, http.MethodPut, "/", `{"site.title": "Second"}`)

	resp := h.do(h.public, http.MethodGet, "/public", "")
	var payload struct {
		Data map[string]json.RawMessage `json:"data"`
	}
	decode(t, resp, &payload)

	if string(payload.Data["site.title"]) != `"Second"` {
		t.Errorf("site.title = %s, want the updated value", payload.Data["site.title"])
	}
	if string(payload.Data["site.description"]) != `"Kept"` {
		t.Errorf("site.description = %s, want the untouched value", payload.Data["site.description"])
	}
}

func TestSettingsCanBeDeleted(t *testing.T) {
	h := newHarness(t)

	h.do(h.admin, http.MethodPut, "/", `{"site.footer": "Footer text"}`)

	if resp := h.do(h.admin, http.MethodDelete, "/site.footer", ""); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete = %d, want 204", resp.StatusCode)
	}
	if resp := h.do(h.admin, http.MethodDelete, "/site.footer", ""); resp.StatusCode != http.StatusNotFound {
		t.Errorf("deleting twice = %d, want 404", resp.StatusCode)
	}
}

func TestPublicEndpointStartsEmptyRatherThanFailing(t *testing.T) {
	h := newHarness(t)

	resp := h.do(h.public, http.MethodGet, "/public", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200 with no settings configured", resp.StatusCode)
	}

	var payload struct {
		Data map[string]json.RawMessage `json:"data"`
	}
	decode(t, resp, &payload)
	if len(payload.Data) != 0 {
		t.Errorf("data = %v, want an empty object", payload.Data)
	}
}
