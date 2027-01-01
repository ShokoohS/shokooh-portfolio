package project_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/kernel"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/cache"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/httpx"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/testsupport"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/project"
)

type harness struct {
	t      *testing.T
	pool   *pgxpool.Pool
	public *httptest.Server
	admin  *httptest.Server
	module *project.Module
}

func newHarness(t *testing.T) *harness {
	t.Helper()

	pool := testsupport.Content(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))

	module := project.New(project.Dependencies{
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
		t:      t,
		pool:   pool,
		public: wrap(module.PublicProjectRoutes()),
		admin:  wrap(module.AdminProjectRoutes()),
		module: module,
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

func (h *harness) seedTechnology(slug string) string {
	h.t.Helper()

	server := httptest.NewServer(httpx.RequestID(h.module.AdminTechnologyRoutes()))
	h.t.Cleanup(server.Close)

	resp := h.do(server, http.MethodPost, "/",
		`{"slug":"`+slug+`","name":"`+slug+`","usage_context":"portfolio","display_order":0,"is_visible":true}`)
	if resp.StatusCode != http.StatusCreated {
		h.t.Fatalf("seeding technology = %d, want 201", resp.StatusCode)
	}

	var payload struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	decode(h.t, resp, &payload)
	return payload.Data.ID
}

func publishedPayload(slug, title, extra string) string {
	return `{
      "is_featured": true,
      "display_order": 0,
      "repository_url": "https://github.com/example/repo",
      ` + extra + `
      "translations": {
        "en": {
          "slug": "` + slug + `",
          "title": "` + title + `",
          "summary": "A case study about building something.",
          "status": "published",
          "sections": [
            {"kind":"overview","display_order":0,"body":"What it is."},
            {"kind":"architecture","display_order":1,"body":"How it is built."}
          ]
        },
        "fa": {
          "slug": "` + slug + `-fa",
          "title": "عنوان فارسی",
          "summary": "خلاصه فارسی",
          "status": "draft",
          "sections": [{"kind":"overview","display_order":0,"body":"مرور کلی"}]
        }
      }
    }`
}

func (h *harness) createProject(body string) string {
	h.t.Helper()

	resp := h.do(h.admin, http.MethodPost, "/", body)
	if resp.StatusCode != http.StatusCreated {
		var problem httpx.Problem
		decode(h.t, resp, &problem)
		h.t.Fatalf("creating project = %d (%v), want 201", resp.StatusCode, problem.Errors)
	}

	var payload struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	decode(h.t, resp, &payload)
	return payload.Data.ID
}

func TestCreatedProjectIsServedOnlyInItsPublishedLocale(t *testing.T) {
	h := newHarness(t)
	h.createProject(publishedPayload("event-pipeline", "Event pipeline", ""))

	english := h.do(h.public, http.MethodGet, "/?locale=en", "")
	if english.StatusCode != http.StatusOK {
		t.Fatalf("GET /?locale=en = %d, want 200", english.StatusCode)
	}

	var englishPage struct {
		Data []struct {
			Slug  string `json:"slug"`
			Title string `json:"title"`
		} `json:"data"`
		Meta httpx.Meta `json:"meta"`
	}
	decode(t, english, &englishPage)

	if len(englishPage.Data) != 1 {
		t.Fatalf("english listing returned %d projects, want 1", len(englishPage.Data))
	}
	if englishPage.Data[0].Slug != "event-pipeline" {
		t.Errorf("slug = %q, want \"event-pipeline\"", englishPage.Data[0].Slug)
	}
	if englishPage.Meta.Total != 1 {
		t.Errorf("meta.total = %d, want 1", englishPage.Meta.Total)
	}

	persian := h.do(h.public, http.MethodGet, "/?locale=fa", "")
	var persianPage struct {
		Data []json.RawMessage `json:"data"`
	}
	decode(t, persian, &persianPage)

	if len(persianPage.Data) != 0 {
		t.Errorf("persian listing returned %d projects, want 0 because that locale is still a draft",
			len(persianPage.Data))
	}
}

func TestDraftLocaleDetailIsNotReachable(t *testing.T) {
	h := newHarness(t)
	h.createProject(publishedPayload("hidden-draft", "Hidden draft", ""))

	resp := h.do(h.public, http.MethodGet, "/hidden-draft-fa?locale=fa", "")
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("GET a draft translation = %d, want 404", resp.StatusCode)
	}
}

func TestPublishedDetailCarriesSectionsInOrder(t *testing.T) {
	h := newHarness(t)
	h.createProject(publishedPayload("ordered-sections", "Ordered sections", ""))

	resp := h.do(h.public, http.MethodGet, "/ordered-sections?locale=en", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET detail = %d, want 200", resp.StatusCode)
	}

	var payload struct {
		Data struct {
			Title    string `json:"title"`
			Sections []struct {
				Kind         string `json:"kind"`
				DisplayOrder int    `json:"display_order"`
			} `json:"sections"`
		} `json:"data"`
	}
	decode(t, resp, &payload)

	if len(payload.Data.Sections) != 2 {
		t.Fatalf("sections = %d, want 2", len(payload.Data.Sections))
	}
	if payload.Data.Sections[0].Kind != "overview" {
		t.Errorf("first section = %q, want \"overview\"", payload.Data.Sections[0].Kind)
	}
	if payload.Data.Sections[1].Kind != "architecture" {
		t.Errorf("second section = %q, want \"architecture\"", payload.Data.Sections[1].Kind)
	}
}

func TestPublishingRequiresAnOverviewSection(t *testing.T) {
	h := newHarness(t)

	body := `{
      "translations": {
        "en": {
          "slug": "no-overview",
          "title": "No overview",
          "summary": "Summary present.",
          "status": "published",
          "sections": [{"kind":"results","display_order":0,"body":"Outcomes."}]
        }
      }
    }`

	resp := h.do(h.admin, http.MethodPost, "/", body)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("publishing without an overview = %d, want 422", resp.StatusCode)
	}

	var problem httpx.Problem
	decode(t, resp, &problem)

	if !mentions(problem, "overview_required") {
		t.Errorf("response does not explain the missing overview: %+v", problem.Errors)
	}
}

func TestPublishingRequiresASummary(t *testing.T) {
	h := newHarness(t)

	body := `{
      "translations": {
        "en": {
          "slug": "no-summary",
          "title": "No summary",
          "summary": "",
          "status": "published",
          "sections": [{"kind":"overview","display_order":0,"body":"Overview."}]
        }
      }
    }`

	resp := h.do(h.admin, http.MethodPost, "/", body)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("publishing without a summary = %d, want 422", resp.StatusCode)
	}
}

func TestDraftMayOmitOverviewAndSummary(t *testing.T) {
	h := newHarness(t)

	body := `{
      "translations": {
        "en": {
          "slug": "work-in-progress",
          "title": "Work in progress",
          "summary": "",
          "status": "draft",
          "sections": []
        }
      }
    }`

	resp := h.do(h.admin, http.MethodPost, "/", body)
	if resp.StatusCode != http.StatusCreated {
		var problem httpx.Problem
		decode(t, resp, &problem)
		t.Fatalf("creating a draft = %d (%v), want 201", resp.StatusCode, problem.Errors)
	}
}

func TestSlugMustBeUniquePerLocale(t *testing.T) {
	h := newHarness(t)
	h.createProject(publishedPayload("taken-slug", "First", ""))

	resp := h.do(h.admin, http.MethodPost, "/", publishedPayload("taken-slug", "Second", ""))
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("reusing a slug = %d, want 422", resp.StatusCode)
	}

	var problem httpx.Problem
	decode(t, resp, &problem)
	if !mentions(problem, "taken") {
		t.Errorf("response does not report the slug clash: %+v", problem.Errors)
	}
}

func TestPublishedAtIsStampedOnceAndKept(t *testing.T) {
	h := newHarness(t)
	id := h.createProject(publishedPayload("stable-timestamp", "Stable timestamp", ""))

	first := h.do(h.admin, http.MethodGet, "/"+id, "")
	var before adminResponse
	decode(t, first, &before)

	publishedAt := before.publishedAt(t, "en")
	if publishedAt == "" {
		t.Fatal("published_at was not stamped on a published translation")
	}

	update := h.do(h.admin, http.MethodPut, "/"+id,
		publishedPayload("stable-timestamp", "Stable timestamp renamed", ""))
	if update.StatusCode != http.StatusOK {
		t.Fatalf("update = %d, want 200", update.StatusCode)
	}

	var after adminResponse
	decode(t, update, &after)

	if got := after.publishedAt(t, "en"); got != publishedAt {
		t.Errorf("published_at changed on update: %q then %q", publishedAt, got)
	}
}

func TestUnknownTechnologyIsRejected(t *testing.T) {
	h := newHarness(t)

	body := publishedPayload("bad-technology", "Bad technology",
		`"technology_ids": ["11111111-1111-1111-1111-111111111111"],`)

	resp := h.do(h.admin, http.MethodPost, "/", body)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("unknown technology = %d, want 422", resp.StatusCode)
	}

	var problem httpx.Problem
	decode(t, resp, &problem)
	if !mentions(problem, "not_found") {
		t.Errorf("response does not report the unknown technology: %+v", problem.Errors)
	}
}

func TestTechnologiesAreReturnedWithProjects(t *testing.T) {
	h := newHarness(t)
	technologyID := h.seedTechnology("go")

	h.createProject(publishedPayload("with-technology", "With technology",
		`"technology_ids": ["`+technologyID+`"],`))

	resp := h.do(h.public, http.MethodGet, "/with-technology?locale=en", "")
	var payload struct {
		Data struct {
			Technologies []struct {
				Slug  string `json:"slug"`
				Usage string `json:"usage_context"`
			} `json:"technologies"`
		} `json:"data"`
	}
	decode(t, resp, &payload)

	if len(payload.Data.Technologies) != 1 {
		t.Fatalf("technologies = %d, want 1", len(payload.Data.Technologies))
	}
	if payload.Data.Technologies[0].Slug != "go" {
		t.Errorf("technology slug = %q, want \"go\"", payload.Data.Technologies[0].Slug)
	}
	if payload.Data.Technologies[0].Usage != "portfolio" {
		t.Errorf("usage_context = %q, want \"portfolio\"; professional experience must not be implied",
			payload.Data.Technologies[0].Usage)
	}
}

func TestTechnologyFilterNarrowsTheListing(t *testing.T) {
	h := newHarness(t)
	goID := h.seedTechnology("golang")
	h.seedTechnology("rust")

	h.createProject(publishedPayload("uses-go", "Uses Go", `"technology_ids": ["`+goID+`"],`))
	h.createProject(publishedPayload("uses-nothing", "Uses nothing", ""))

	resp := h.do(h.public, http.MethodGet, "/?locale=en&tech=golang", "")
	var payload struct {
		Data []struct {
			Slug string `json:"slug"`
		} `json:"data"`
		Meta httpx.Meta `json:"meta"`
	}
	decode(t, resp, &payload)

	if len(payload.Data) != 1 || payload.Data[0].Slug != "uses-go" {
		t.Fatalf("technology filter returned %+v, want only uses-go", payload.Data)
	}
	if payload.Meta.Total != 1 {
		t.Errorf("meta.total = %d, want 1; the count must honour the filter", payload.Meta.Total)
	}
}

func TestPaginationMetadataIsCorrect(t *testing.T) {
	h := newHarness(t)
	for _, slug := range []string{"alpha", "beta", "gamma"} {
		h.createProject(publishedPayload(slug, slug, ""))
	}

	resp := h.do(h.public, http.MethodGet, "/?locale=en&page=2&per_page=2", "")
	var payload struct {
		Data []json.RawMessage `json:"data"`
		Meta httpx.Meta        `json:"meta"`
	}
	decode(t, resp, &payload)

	if len(payload.Data) != 1 {
		t.Errorf("page 2 of 3 items with per_page=2 returned %d items, want 1", len(payload.Data))
	}
	if payload.Meta.Total != 3 {
		t.Errorf("meta.total = %d, want 3", payload.Meta.Total)
	}
	if payload.Meta.TotalPages != 2 {
		t.Errorf("meta.total_pages = %d, want 2", payload.Meta.TotalPages)
	}
}

func TestDeletingAProjectRemovesItFromPublicListings(t *testing.T) {
	h := newHarness(t)
	id := h.createProject(publishedPayload("temporary", "Temporary", ""))

	if resp := h.do(h.admin, http.MethodDelete, "/"+id, ""); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete = %d, want 204", resp.StatusCode)
	}

	resp := h.do(h.public, http.MethodGet, "/temporary?locale=en", "")
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("GET a deleted project = %d, want 404", resp.StatusCode)
	}

	if repeat := h.do(h.admin, http.MethodDelete, "/"+id, ""); repeat.StatusCode != http.StatusNotFound {
		t.Errorf("deleting twice = %d, want 404", repeat.StatusCode)
	}
}

func TestUnsupportedLocaleIsRejected(t *testing.T) {
	h := newHarness(t)

	resp := h.do(h.public, http.MethodGet, "/?locale=de", "")
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("GET with an unsupported locale = %d, want 422", resp.StatusCode)
	}
}

func TestMalformedAdminPayloadIsRejected(t *testing.T) {
	h := newHarness(t)

	if resp := h.do(h.admin, http.MethodPost, "/", `{"translations":`); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("malformed JSON = %d, want 400", resp.StatusCode)
	}
	if resp := h.do(h.admin, http.MethodPost, "/", `{"unknown_field": 1}`); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("unknown field = %d, want 400", resp.StatusCode)
	}
	if resp := h.do(h.admin, http.MethodPost, "/", `{"translations": {}}`); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("no translations = %d, want 422", resp.StatusCode)
	}
}

func TestUpdateReplacesSectionsRatherThanAccumulating(t *testing.T) {
	h := newHarness(t)
	id := h.createProject(publishedPayload("replace-sections", "Replace sections", ""))

	body := `{
      "translations": {
        "en": {
          "slug": "replace-sections",
          "title": "Replace sections",
          "summary": "Now shorter.",
          "status": "published",
          "sections": [{"kind":"overview","display_order":0,"body":"Only this one."}]
        }
      }
    }`

	if resp := h.do(h.admin, http.MethodPut, "/"+id, body); resp.StatusCode != http.StatusOK {
		t.Fatalf("update = %d, want 200", resp.StatusCode)
	}

	resp := h.do(h.public, http.MethodGet, "/replace-sections?locale=en", "")
	var payload struct {
		Data struct {
			Sections []json.RawMessage `json:"sections"`
		} `json:"data"`
	}
	decode(t, resp, &payload)

	if len(payload.Data.Sections) != 1 {
		t.Errorf("sections after update = %d, want 1; the previous sections were not replaced",
			len(payload.Data.Sections))
	}
}

func TestRemovingALocaleDropsItsTranslation(t *testing.T) {
	h := newHarness(t)
	id := h.createProject(publishedPayload("drop-locale", "Drop locale", ""))

	body := `{
      "translations": {
        "en": {
          "slug": "drop-locale",
          "title": "Drop locale",
          "summary": "English only now.",
          "status": "published",
          "sections": [{"kind":"overview","display_order":0,"body":"Overview."}]
        }
      }
    }`

	if resp := h.do(h.admin, http.MethodPut, "/"+id, body); resp.StatusCode != http.StatusOK {
		t.Fatalf("update = %d, want 200", resp.StatusCode)
	}

	var remaining int
	err := h.pool.QueryRow(t.Context(),
		"SELECT count(*) FROM project_translations WHERE project_id = $1", id).Scan(&remaining)
	if err != nil {
		t.Fatalf("counting translations failed: %v", err)
	}
	if remaining != 1 {
		t.Errorf("translations = %d, want 1 after removing the Persian locale", remaining)
	}
}

type adminResponse struct {
	Data struct {
		Translations []struct {
			Locale      string `json:"locale"`
			PublishedAt string `json:"published_at"`
		} `json:"translations"`
	} `json:"data"`
}

func (a adminResponse) publishedAt(t *testing.T, locale string) string {
	t.Helper()
	for _, translation := range a.Data.Translations {
		if translation.Locale == locale {
			return translation.PublishedAt
		}
	}
	return ""
}

func mentions(problem httpx.Problem, code string) bool {
	for _, fieldError := range problem.Errors {
		if fieldError.Code == code {
			return true
		}
	}
	return false
}

func TestPersianSlugRoundTripsThroughTheApi(t *testing.T) {
	h := newHarness(t)

	body := `{
      "translations": {
        "fa": {
          "slug": "سکوی-نمونه‌کار",
          "title": "سکوی نمونه‌کار",
          "summary": "یک مونولیت ماژولار",
          "status": "published",
          "sections": [{"kind":"overview","display_order":0,"body":"مرور کلی"}]
        }
      }
    }`

	resp := h.do(h.admin, http.MethodPost, "/", body)
	if resp.StatusCode != http.StatusCreated {
		var problem httpx.Problem
		decode(t, resp, &problem)
		t.Fatalf("creating a project with a Persian slug = %d (%v), want 201", resp.StatusCode, problem.Errors)
	}

	detail := h.do(h.public, http.MethodGet, "/"+url.PathEscape("سکوی-نمونه‌کار")+"?locale=fa", "")
	if detail.StatusCode != http.StatusOK {
		t.Fatalf("GET a Persian slug = %d, want 200", detail.StatusCode)
	}

	var payload struct {
		Data struct {
			Slug  string `json:"slug"`
			Title string `json:"title"`
		} `json:"data"`
	}
	decode(t, detail, &payload)

	if payload.Data.Slug != "سکوی-نمونه‌کار" {
		t.Errorf("slug = %q, want the Persian slug unchanged", payload.Data.Slug)
	}
	if payload.Data.Title != "سکوی نمونه‌کار" {
		t.Errorf("title = %q", payload.Data.Title)
	}
}

func TestSlugWithSpacesIsRejected(t *testing.T) {
	h := newHarness(t)

	body := `{
      "translations": {
        "en": {
          "slug": "not a slug",
          "title": "Invalid",
          "summary": "Summary.",
          "status": "draft",
          "sections": []
        }
      }
    }`

	resp := h.do(h.admin, http.MethodPost, "/", body)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("slug containing spaces = %d, want 422", resp.StatusCode)
	}
}
