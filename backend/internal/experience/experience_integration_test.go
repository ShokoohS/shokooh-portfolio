package experience_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/experience"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/kernel"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/cache"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/httpx"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/testsupport"
)

type harness struct {
	t      *testing.T
	public *httptest.Server
	admin  *httptest.Server
}

func newHarness(t *testing.T) *harness {
	t.Helper()

	pool := testsupport.Content(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))

	module := experience.New(experience.Dependencies{
		Pool:          pool,
		Cache:         cache.NewNoop(),
		DefaultLocale: kernel.LocaleEnglish,
		Logger:        log,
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

const currentRole = `{
  "company_name": "Example Technologies",
  "location": "Isfahan, Iran",
  "started_on": "2021-03-01",
  "display_order": 0,
  "is_visible": true,
  "translations": {
    "en": {
      "job_title": "Senior Backend Developer",
      "company_description": "An enterprise software company.",
      "summary": "Backend services for a multi-tenant platform.",
      "responsibilities": ["Designed services", "Owned features end to end"],
      "achievements": ["Delivered a reservation backend"]
    },
    "fa": {
      "job_title": "توسعه‌دهنده ارشد بک‌اند",
      "company_description": "یک شرکت نرم‌افزاری",
      "summary": "خلاصه",
      "responsibilities": ["طراحی سرویس‌ها"],
      "achievements": []
    }
  }
}`

func (h *harness) create(body string) string {
	h.t.Helper()

	resp := h.do(h.admin, http.MethodPost, "/", body)
	if resp.StatusCode != http.StatusCreated {
		var problem httpx.Problem
		decode(h.t, resp, &problem)
		h.t.Fatalf("create = %d (%v), want 201", resp.StatusCode, problem.Errors)
	}

	var payload struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	decode(h.t, resp, &payload)
	return payload.Data.ID
}

type publicExperience struct {
	CompanyName      string   `json:"company_name"`
	JobTitle         string   `json:"job_title"`
	IsCurrent        bool     `json:"is_current"`
	Responsibilities []string `json:"responsibilities"`
	Achievements     []string `json:"achievements"`
}

func (h *harness) list(locale string) []publicExperience {
	h.t.Helper()

	resp := h.do(h.public, http.MethodGet, "/?locale="+locale, "")
	if resp.StatusCode != http.StatusOK {
		h.t.Fatalf("GET /?locale=%s = %d, want 200", locale, resp.StatusCode)
	}

	var payload struct {
		Data []publicExperience `json:"data"`
	}
	decode(h.t, resp, &payload)
	return payload.Data
}

func TestHighlightsAreSplitByKindAndLocale(t *testing.T) {
	h := newHarness(t)
	h.create(currentRole)

	english := h.list("en")
	if len(english) != 1 {
		t.Fatalf("english listing returned %d entries, want 1", len(english))
	}
	if english[0].JobTitle != "Senior Backend Developer" {
		t.Errorf("job_title = %q", english[0].JobTitle)
	}
	if len(english[0].Responsibilities) != 2 {
		t.Errorf("responsibilities = %d, want 2", len(english[0].Responsibilities))
	}
	if len(english[0].Achievements) != 1 {
		t.Errorf("achievements = %d, want 1", len(english[0].Achievements))
	}

	persian := h.list("fa")
	if len(persian) != 1 {
		t.Fatalf("persian listing returned %d entries, want 1", len(persian))
	}
	if persian[0].JobTitle == english[0].JobTitle {
		t.Error("the Persian listing returned the English job title")
	}
	if len(persian[0].Responsibilities) != 1 {
		t.Errorf("persian responsibilities = %d, want 1", len(persian[0].Responsibilities))
	}
	if len(persian[0].Achievements) != 0 {
		t.Errorf("persian achievements = %d, want 0", len(persian[0].Achievements))
	}
}

func TestOngoingRoleIsMarkedCurrent(t *testing.T) {
	h := newHarness(t)
	h.create(currentRole)

	entries := h.list("en")
	if !entries[0].IsCurrent {
		t.Error("a role without an end date was not marked as current")
	}
}

func TestEndDateBeforeStartIsRejected(t *testing.T) {
	h := newHarness(t)

	body := `{
      "company_name": "Backwards",
      "started_on": "2023-01-01",
      "ended_on": "2022-01-01",
      "translations": {"en": {"job_title": "Engineer"}}
    }`

	resp := h.do(h.admin, http.MethodPost, "/", body)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("reversed dates = %d, want 422", resp.StatusCode)
	}
}

func TestMissingJobTitleIsRejected(t *testing.T) {
	h := newHarness(t)

	body := `{
      "company_name": "Nameless",
      "started_on": "2023-01-01",
      "translations": {"en": {"job_title": "   "}}
    }`

	resp := h.do(h.admin, http.MethodPost, "/", body)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("blank job title = %d, want 422", resp.StatusCode)
	}
}

func TestHiddenExperienceIsNotPublic(t *testing.T) {
	h := newHarness(t)

	hidden := strings.Replace(currentRole, `"is_visible": true`, `"is_visible": false`, 1)
	h.create(hidden)

	if entries := h.list("en"); len(entries) != 0 {
		t.Errorf("public listing returned %d hidden entries, want 0", len(entries))
	}

	resp := h.do(h.admin, http.MethodGet, "/", "")
	var payload struct {
		Data []json.RawMessage `json:"data"`
	}
	decode(t, resp, &payload)
	if len(payload.Data) != 1 {
		t.Errorf("admin listing returned %d entries, want 1", len(payload.Data))
	}
}

func TestUpdateReplacesHighlights(t *testing.T) {
	h := newHarness(t)
	id := h.create(currentRole)

	body := `{
      "company_name": "Example Technologies",
      "location": "Isfahan, Iran",
      "started_on": "2021-03-01",
      "is_visible": true,
      "translations": {
        "en": {
          "job_title": "Senior Backend Developer",
          "responsibilities": ["Only one now"],
          "achievements": []
        }
      }
    }`

	if resp := h.do(h.admin, http.MethodPut, "/"+id, body); resp.StatusCode != http.StatusOK {
		t.Fatalf("update = %d, want 200", resp.StatusCode)
	}

	entries := h.list("en")
	if len(entries[0].Responsibilities) != 1 {
		t.Errorf("responsibilities after update = %d, want 1", len(entries[0].Responsibilities))
	}
	if len(entries[0].Achievements) != 0 {
		t.Errorf("achievements after update = %d, want 0", len(entries[0].Achievements))
	}

	if persian := h.list("fa"); len(persian) != 0 {
		t.Errorf("the Persian translation survived its removal: %d entries", len(persian))
	}
}

func TestDeleteRemovesTheExperience(t *testing.T) {
	h := newHarness(t)
	id := h.create(currentRole)

	if resp := h.do(h.admin, http.MethodDelete, "/"+id, ""); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete = %d, want 204", resp.StatusCode)
	}
	if entries := h.list("en"); len(entries) != 0 {
		t.Errorf("listing after delete returned %d entries, want 0", len(entries))
	}
	if resp := h.do(h.admin, http.MethodDelete, "/"+id, ""); resp.StatusCode != http.StatusNotFound {
		t.Errorf("deleting twice = %d, want 404", resp.StatusCode)
	}
}
