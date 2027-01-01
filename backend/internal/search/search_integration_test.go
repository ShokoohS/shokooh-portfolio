package search_test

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

	"github.com/shokoohs/shokooh-portfolio/backend/internal/blog"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/kernel"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/cache"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/httpx"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/testsupport"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/project"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/search"
)

type harness struct {
	t        *testing.T
	pool     *pgxpool.Pool
	search   *httptest.Server
	projects *httptest.Server
	posts    *httptest.Server
}

func newHarness(t *testing.T) *harness {
	t.Helper()

	pool := testsupport.SearchContent(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))

	searchModule := search.New(search.Dependencies{
		Pool: pool, Cache: cache.NewNoop(), DefaultLocale: kernel.LocaleEnglish, Logger: log,
	})
	projectModule := project.New(project.Dependencies{
		Pool: pool, Cache: cache.NewNoop(), DefaultLocale: kernel.LocaleEnglish, Logger: log,
	})
	blogModule := blog.New(blog.Dependencies{
		Pool: pool, Cache: cache.NewNoop(), DefaultLocale: kernel.LocaleEnglish, Logger: log,
	})

	wrap := func(handler http.Handler) *httptest.Server {
		server := httptest.NewServer(httpx.RequestID(httpx.WithLogger(log)(handler)))
		t.Cleanup(server.Close)
		return server
	}

	return &harness{
		t:        t,
		pool:     pool,
		search:   wrap(searchModule.Routes()),
		projects: wrap(projectModule.AdminProjectRoutes()),
		posts:    wrap(blogModule.AdminPostRoutes()),
	}
}

func (h *harness) post(server *httptest.Server, body string) {
	h.t.Helper()

	req, err := http.NewRequestWithContext(h.t.Context(), http.MethodPost, server.URL+"/", strings.NewReader(body))
	if err != nil {
		h.t.Fatalf("building request failed: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Fatalf("request failed: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusCreated {
		raw, _ := io.ReadAll(resp.Body)
		h.t.Fatalf("create = %d, want 201: %s", resp.StatusCode, raw)
	}
}

type results struct {
	Data struct {
		Projects []struct {
			Slug  string `json:"slug"`
			Title string `json:"title"`
		} `json:"projects"`
		Posts []struct {
			Slug  string `json:"slug"`
			Title string `json:"title"`
		} `json:"posts"`
		Total int `json:"total"`
	} `json:"data"`
}

func (h *harness) query(term, locale, extra string) results {
	h.t.Helper()

	path := "/?q=" + url.QueryEscape(term) + "&locale=" + locale + extra

	req, err := http.NewRequestWithContext(h.t.Context(), http.MethodGet, h.search.URL+path, http.NoBody)
	if err != nil {
		h.t.Fatalf("building request failed: %v", err)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Fatalf("search failed: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(resp.Body)
		h.t.Fatalf("search = %d, want 200: %s", resp.StatusCode, raw)
	}

	var payload results
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		h.t.Fatalf("decoding search results failed: %v", err)
	}
	return payload
}

func (h *harness) seed() {
	h.t.Helper()

	h.post(h.projects, `{
      "translations": {
        "en": {"slug":"outbox-pipeline","title":"Transactional outbox pipeline",
               "summary":"Reliable cross-service messaging with RabbitMQ.","status":"published",
               "sections":[{"kind":"overview","display_order":0,
                            "body":"The outbox pattern keeps the database and the broker consistent."}]},
        "fa": {"slug":"خط-لوله-صندوق-خروجی","title":"خط لوله صندوق خروجی",
               "summary":"پیام‌رسانی مطمئن بین سرویس‌ها","status":"published",
               "sections":[{"kind":"overview","display_order":0,"body":"الگوی صندوق خروجی"}]}
      }}`)

	h.post(h.posts, `{
      "translations": {
        "en": {"slug":"why-modular-monoliths","title":"Why modular monoliths",
               "excerpt":"One deployable unit, honest boundaries.","status":"published",
               "content":{"type":"doc","content":[{"type":"paragraph","content":[
                 {"type":"text","text":"A modular monolith keeps boundaries without distributed transactions."}]}]}},
        "fa": {"slug":"چرا-مونولیت-ماژولار","title":"چرا مونولیت ماژولار",
               "excerpt":"یک واحد استقرار","status":"published",
               "content":{"type":"doc","content":[{"type":"paragraph","content":[
                 {"type":"text","text":"مونولیت ماژولار مرزها را حفظ می‌کند"}]}]}}
      }}`)
}

func TestEnglishTermMatchesBothKinds(t *testing.T) {
	h := newHarness(t)
	h.seed()

	found := h.query("outbox", "en", "")
	if len(found.Data.Projects) != 1 {
		t.Errorf("projects = %d, want 1", len(found.Data.Projects))
	}
	if found.Data.Projects[0].Slug != "outbox-pipeline" {
		t.Errorf("project slug = %q", found.Data.Projects[0].Slug)
	}

	monolith := h.query("monolith", "en", "")
	if len(monolith.Data.Posts) != 1 {
		t.Errorf("posts = %d, want 1", len(monolith.Data.Posts))
	}
}

func TestSearchMatchesBodyContentNotOnlyTitles(t *testing.T) {
	h := newHarness(t)
	h.seed()

	found := h.query("distributed transactions", "en", "")
	if len(found.Data.Posts) != 1 {
		t.Errorf("a phrase from the body returned %d posts, want 1", len(found.Data.Posts))
	}
}

func TestLocaleScopesResults(t *testing.T) {
	h := newHarness(t)
	h.seed()

	english := h.query("outbox", "fa", "")
	if english.Data.Total != 0 {
		t.Errorf("an English term returned %d Persian results, want 0", english.Data.Total)
	}
}

func TestPersianTermMatches(t *testing.T) {
	h := newHarness(t)
	h.seed()

	found := h.query("صندوق", "fa", "")
	if len(found.Data.Projects) != 1 {
		t.Fatalf("a Persian term returned %d projects, want 1", len(found.Data.Projects))
	}
	if found.Data.Projects[0].Title != "خط لوله صندوق خروجی" {
		t.Errorf("title = %q", found.Data.Projects[0].Title)
	}
}

func TestPersianSearchIgnoresZeroWidthNonJoiner(t *testing.T) {
	h := newHarness(t)
	h.seed()

	withJoiner := h.query("می‌کند", "fa", "")
	withoutJoiner := h.query("میکند", "fa", "")

	if len(withJoiner.Data.Posts) != len(withoutJoiner.Data.Posts) {
		t.Errorf("a zero-width non-joiner changed the result count: %d vs %d",
			len(withJoiner.Data.Posts), len(withoutJoiner.Data.Posts))
	}
	if len(withoutJoiner.Data.Posts) != 1 {
		t.Errorf("searching without the joiner returned %d posts, want 1", len(withoutJoiner.Data.Posts))
	}
}

func TestArabicSpellingFindsPersianContent(t *testing.T) {
	h := newHarness(t)
	h.seed()

	arabic := h.query("ماژولار", "fa", "")
	if len(arabic.Data.Posts) != 1 {
		t.Fatalf("the Persian spelling returned %d posts, want 1", len(arabic.Data.Posts))
	}

	withArabicKaf := h.query("مرزهاي", "fa", "")
	withPersianKaf := h.query("مرزهای", "fa", "")
	if len(withArabicKaf.Data.Posts) != len(withPersianKaf.Data.Posts) {
		t.Errorf("Arabic and Persian yeh gave different results: %d vs %d",
			len(withArabicKaf.Data.Posts), len(withPersianKaf.Data.Posts))
	}
}

func TestTypeFilterNarrowsResults(t *testing.T) {
	h := newHarness(t)
	h.seed()

	onlyPosts := h.query("monolith", "en", "&type=post")
	if len(onlyPosts.Data.Projects) != 0 {
		t.Errorf("type=post returned %d projects, want 0", len(onlyPosts.Data.Projects))
	}

	onlyProjects := h.query("outbox", "en", "&type=project")
	if len(onlyProjects.Data.Posts) != 0 {
		t.Errorf("type=project returned %d posts, want 0", len(onlyProjects.Data.Posts))
	}
}

func TestDraftsAreNotSearchable(t *testing.T) {
	h := newHarness(t)

	h.post(h.projects, `{
      "translations": {"en": {"slug":"secret-project","title":"Secret project",
        "summary":"Nothing to see.","status":"draft",
        "sections":[{"kind":"overview","display_order":0,"body":"A confidential overview."}]}}}`)

	found := h.query("confidential", "en", "")
	if found.Data.Total != 0 {
		t.Errorf("a draft appeared in search results: %+v", found.Data)
	}
}

func TestShortAndMissingQueriesAreRejected(t *testing.T) {
	h := newHarness(t)

	for path, want := range map[string]int{
		"/?q=a&locale=en":       http.StatusUnprocessableEntity,
		"/?locale=en":           http.StatusUnprocessableEntity,
		"/?q=outbox&type=thing": http.StatusUnprocessableEntity,
		"/?q=outbox&locale=de":  http.StatusUnprocessableEntity,
	} {
		t.Run(path, func(t *testing.T) {
			req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, h.search.URL+path, http.NoBody)
			if err != nil {
				t.Fatalf("building request failed: %v", err)
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatalf("request failed: %v", err)
			}
			defer func() { _ = resp.Body.Close() }()

			if resp.StatusCode != want {
				t.Errorf("status = %d, want %d", resp.StatusCode, want)
			}
		})
	}
}

func TestNoMatchesReturnsEmptyArraysNotNull(t *testing.T) {
	h := newHarness(t)
	h.seed()

	found := h.query("nonexistentterm", "en", "")
	if found.Data.Total != 0 {
		t.Errorf("total = %d, want 0", found.Data.Total)
	}
	if found.Data.Projects == nil || found.Data.Posts == nil {
		t.Error("empty results serialised as null rather than []")
	}
}
