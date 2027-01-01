package skill_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/kernel"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/cache"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/httpx"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/testsupport"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/skill"
)

type harness struct {
	t          *testing.T
	public     *httptest.Server
	categories *httptest.Server
	skills     *httptest.Server
}

func newHarness(t *testing.T) *harness {
	t.Helper()

	pool := testsupport.Content(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))

	module := skill.New(skill.Dependencies{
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

	return &harness{
		t:          t,
		public:     wrap(module.PublicRoutes()),
		categories: wrap(module.AdminCategoryRoutes()),
		skills:     wrap(module.AdminSkillRoutes()),
	}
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

func (h *harness) createCategory(slug string) string {
	h.t.Helper()

	body := `{
      "slug": "` + slug + `",
      "display_order": 0,
      "is_visible": true,
      "translations": {
        "en": {"name": "Backend"},
        "fa": {"name": "بک‌اند"}
      }
    }`

	resp := h.do(h.categories, http.MethodPost, "/", body)
	if resp.StatusCode != http.StatusCreated {
		var problem httpx.Problem
		decode(h.t, resp, &problem)
		h.t.Fatalf("create category = %d (%v), want 201", resp.StatusCode, problem.Errors)
	}

	var payload struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	decode(h.t, resp, &payload)
	return payload.Data.ID
}

func (h *harness) createSkill(categoryID, name, label string, visible bool) *http.Response {
	h.t.Helper()

	proficiency := "null"
	if label != "" {
		proficiency = `"` + label + `"`
	}

	body := `{
      "category_id": "` + categoryID + `",
      "proficiency_label": ` + proficiency + `,
      "display_order": 0,
      "is_visible": ` + boolText(visible) + `,
      "translations": {
        "en": {"name": "` + name + `", "description": "Used in production."},
        "fa": {"name": "` + name + ` فارسی", "description": ""}
      }
    }`

	return h.do(h.skills, http.MethodPost, "/", body)
}

func boolText(value bool) string {
	if value {
		return "true"
	}
	return "false"
}

type publicCategory struct {
	Slug   string `json:"slug"`
	Name   string `json:"name"`
	Skills []struct {
		Name             string  `json:"name"`
		ProficiencyLabel *string `json:"proficiency_label"`
	} `json:"skills"`
}

func (h *harness) list(locale string) []publicCategory {
	h.t.Helper()

	resp := h.do(h.public, http.MethodGet, "/?locale="+locale, "")
	if resp.StatusCode != http.StatusOK {
		h.t.Fatalf("GET /?locale=%s = %d, want 200", locale, resp.StatusCode)
	}

	var payload struct {
		Data []publicCategory `json:"data"`
	}
	decode(h.t, resp, &payload)
	return payload.Data
}

func TestSkillsAreGroupedUnderTheirCategory(t *testing.T) {
	h := newHarness(t)
	categoryID := h.createCategory("backend")

	if resp := h.createSkill(categoryID, "Go", "exploring", true); resp.StatusCode != http.StatusCreated {
		t.Fatalf("create skill = %d, want 201", resp.StatusCode)
	}
	if resp := h.createSkill(categoryID, "C#", "professional", true); resp.StatusCode != http.StatusCreated {
		t.Fatalf("create skill = %d, want 201", resp.StatusCode)
	}

	categories := h.list("en")
	if len(categories) != 1 {
		t.Fatalf("categories = %d, want 1", len(categories))
	}
	if categories[0].Name != "Backend" {
		t.Errorf("category name = %q, want \"Backend\"", categories[0].Name)
	}
	if len(categories[0].Skills) != 2 {
		t.Fatalf("skills = %d, want 2", len(categories[0].Skills))
	}
}

func TestLocaleSelectsTheTranslatedNames(t *testing.T) {
	h := newHarness(t)
	categoryID := h.createCategory("backend")
	h.createSkill(categoryID, "Go", "exploring", true)

	persian := h.list("fa")
	if len(persian) != 1 {
		t.Fatalf("persian categories = %d, want 1", len(persian))
	}
	if persian[0].Name != "بک‌اند" {
		t.Errorf("persian category name = %q, want the Persian translation", persian[0].Name)
	}
	if !strings.Contains(persian[0].Skills[0].Name, "فارسی") {
		t.Errorf("persian skill name = %q, want the Persian translation", persian[0].Skills[0].Name)
	}
}

func TestProficiencyLabelIsOptionalAndConstrained(t *testing.T) {
	h := newHarness(t)
	categoryID := h.createCategory("backend")

	if resp := h.createSkill(categoryID, "Unlabelled", "", true); resp.StatusCode != http.StatusCreated {
		t.Fatalf("skill without a proficiency label = %d, want 201", resp.StatusCode)
	}

	categories := h.list("en")
	if categories[0].Skills[0].ProficiencyLabel != nil {
		t.Error("a skill without a label reported one")
	}

	resp := h.createSkill(categoryID, "Rated", "expert", true)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("invented proficiency label = %d, want 422", resp.StatusCode)
	}
}

func TestHiddenSkillIsNotPublic(t *testing.T) {
	h := newHarness(t)
	categoryID := h.createCategory("backend")
	h.createSkill(categoryID, "Hidden", "working", false)

	categories := h.list("en")
	if len(categories) != 1 {
		t.Fatalf("categories = %d, want 1", len(categories))
	}
	if len(categories[0].Skills) != 0 {
		t.Errorf("public listing returned %d hidden skills, want 0", len(categories[0].Skills))
	}
}

func TestSkillRequiresAnExistingCategory(t *testing.T) {
	h := newHarness(t)

	resp := h.createSkill("11111111-1111-1111-1111-111111111111", "Orphan", "working", true)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("skill with an unknown category = %d, want 422", resp.StatusCode)
	}
}

func TestCategorySlugMustBeUnique(t *testing.T) {
	h := newHarness(t)
	h.createCategory("backend")

	body := `{
      "slug": "backend",
      "display_order": 1,
      "is_visible": true,
      "translations": {"en": {"name": "Duplicate"}}
    }`

	resp := h.do(h.categories, http.MethodPost, "/", body)
	if resp.StatusCode != http.StatusConflict {
		t.Errorf("duplicate slug = %d, want 409", resp.StatusCode)
	}
}

func TestDeletingACategoryRemovesItsSkills(t *testing.T) {
	h := newHarness(t)
	categoryID := h.createCategory("backend")
	h.createSkill(categoryID, "Go", "exploring", true)

	resp := h.do(h.categories, http.MethodDelete, "/"+categoryID, "")
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete category = %d, want 204", resp.StatusCode)
	}

	if categories := h.list("en"); len(categories) != 0 {
		t.Errorf("listing after delete returned %d categories, want 0", len(categories))
	}

	listing := h.do(h.skills, http.MethodGet, "/", "")
	var payload struct {
		Data []json.RawMessage `json:"data"`
	}
	decode(t, listing, &payload)
	if len(payload.Data) != 0 {
		t.Errorf("%d skills survived their category being deleted", len(payload.Data))
	}
}

func TestCategoryRequiresAName(t *testing.T) {
	h := newHarness(t)

	body := `{
      "slug": "nameless",
      "display_order": 0,
      "is_visible": true,
      "translations": {"en": {"name": "  "}}
    }`

	resp := h.do(h.categories, http.MethodPost, "/", body)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("blank category name = %d, want 422", resp.StatusCode)
	}
}
