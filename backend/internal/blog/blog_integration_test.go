package blog_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/blog"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/kernel"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/cache"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/httpx"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/testsupport"
)

type harness struct {
	t          *testing.T
	pool       *pgxpool.Pool
	module     *blog.Module
	public     *httptest.Server
	posts      *httptest.Server
	categories *httptest.Server
	tags       *httptest.Server
}

func newHarness(t *testing.T) *harness {
	t.Helper()

	pool := testsupport.Blog(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))

	module := blog.New(blog.Dependencies{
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
		pool:       pool,
		module:     module,
		public:     wrap(module.PublicRoutes()),
		posts:      wrap(module.AdminPostRoutes()),
		categories: wrap(module.AdminCategoryRoutes()),
		tags:       wrap(module.AdminTagRoutes()),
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

const sampleContent = `{"type":"doc","content":[
  {"type":"heading","attrs":{"level":2},"content":[{"type":"text","text":"Why modular monoliths"}]},
  {"type":"paragraph","content":[
    {"type":"text","text":"Start with "},
    {"type":"text","text":"one deployable","marks":[{"type":"bold"}]},
    {"type":"text","text":" unit."}
  ]},
  {"type":"codeBlock","attrs":{"language":"go"},"content":[{"type":"text","text":"func main() {}"}]}
]}`

func postBody(slug, title, status, content, extra string) string {
	return `{
      "is_featured": true,
      ` + extra + `
      "translations": {
        "en": {
          "slug": "` + slug + `",
          "title": "` + title + `",
          "excerpt": "A short summary for listings.",
          "status": "` + status + `",
          "content": ` + content + `
        }
      }
    }`
}

func (h *harness) createPost(body string) string {
	h.t.Helper()

	resp := h.do(h.posts, http.MethodPost, "/", body)
	if resp.StatusCode != http.StatusCreated {
		var problem httpx.Problem
		decode(h.t, resp, &problem)
		h.t.Fatalf("creating post = %d (%v), want 201", resp.StatusCode, problem.Errors)
	}

	var payload struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	decode(h.t, resp, &payload)
	return payload.Data.ID
}

func TestPublishedPostIsRenderedToSafeHtml(t *testing.T) {
	h := newHarness(t)
	h.createPost(postBody("modular-monoliths", "Modular monoliths", "published", sampleContent, ""))

	resp := h.do(h.public, http.MethodGet, "/posts/modular-monoliths?locale=en", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET post = %d, want 200", resp.StatusCode)
	}

	var payload struct {
		Data struct {
			Title          string `json:"title"`
			ContentHTML    string `json:"content_html"`
			ReadingMinutes int    `json:"reading_minutes"`
			WordCount      int    `json:"word_count"`
		} `json:"data"`
	}
	decode(t, resp, &payload)

	for _, want := range []string{"<h2>", "<strong>one deployable</strong>", `class="language-go"`} {
		if !strings.Contains(payload.Data.ContentHTML, want) {
			t.Errorf("html does not contain %q: %s", want, payload.Data.ContentHTML)
		}
	}
	if payload.Data.ReadingMinutes < 1 {
		t.Error("reading time was not computed")
	}
	if payload.Data.WordCount == 0 {
		t.Error("word count was not computed")
	}
}

func TestHostileContentIsNeutralisedBeforeStorage(t *testing.T) {
	h := newHarness(t)

	hostile := `{"type":"doc","content":[
      {"type":"paragraph","content":[
        {"type":"text","text":"<img src=x onerror=alert(1)>"},
        {"type":"text","text":"link","marks":[{"type":"link","attrs":{"href":"javascript:alert(1)"}}]}
      ]},
      {"type":"evil","attrs":{"onload":"alert(1)"}}
    ]}`

	h.createPost(postBody("hostile", "Hostile", "published", hostile, ""))

	var stored string
	err := h.pool.QueryRow(t.Context(),
		"SELECT content_html FROM blog_post_translations WHERE slug = 'hostile'").Scan(&stored)
	if err != nil {
		t.Fatalf("reading stored html failed: %v", err)
	}

	for _, forbidden := range []string{"<img", "<a ", "<script", "onload", `href="javascript:`} {
		if strings.Contains(stored, forbidden) {
			t.Errorf("stored html contains the live construct %q: %s", forbidden, stored)
		}
	}

	if !strings.Contains(stored, "&lt;img src=x onerror=alert(1)&gt;") {
		t.Errorf("the hostile markup was not escaped into inert text: %s", stored)
	}
	if !strings.Contains(stored, "link") {
		t.Errorf("the link text was dropped along with its unsafe href: %s", stored)
	}
}

func TestDraftPostIsNotPublic(t *testing.T) {
	h := newHarness(t)
	h.createPost(postBody("work-in-progress", "Work in progress", "draft", sampleContent, ""))

	if resp := h.do(h.public, http.MethodGet, "/posts/work-in-progress?locale=en", ""); resp.StatusCode != http.StatusNotFound {
		t.Errorf("GET a draft = %d, want 404", resp.StatusCode)
	}

	listing := h.do(h.public, http.MethodGet, "/posts?locale=en", "")
	var payload struct {
		Data []json.RawMessage `json:"data"`
	}
	decode(t, listing, &payload)
	if len(payload.Data) != 0 {
		t.Errorf("the listing returned %d drafts, want 0", len(payload.Data))
	}
}

func TestPublishingRequiresContentAndExcerpt(t *testing.T) {
	h := newHarness(t)

	empty := `{"translations":{"en":{"slug":"empty","title":"Empty","excerpt":"Has one.",` +
		`"status":"published","content":{"type":"doc","content":[]}}}}`
	if resp := h.do(h.posts, http.MethodPost, "/", empty); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("publishing an empty post = %d, want 422", resp.StatusCode)
	}

	noExcerpt := `{"translations":{"en":{"slug":"no-excerpt","title":"No excerpt","excerpt":"",` +
		`"status":"published","content":` + sampleContent + `}}}`
	if resp := h.do(h.posts, http.MethodPost, "/", noExcerpt); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("publishing without an excerpt = %d, want 422", resp.StatusCode)
	}
}

func TestScheduledPostRequiresAFutureTime(t *testing.T) {
	h := newHarness(t)

	past := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	body := `{"translations":{"en":{"slug":"past","title":"Past","excerpt":"x","status":"scheduled",` +
		`"scheduled_for":"` + past + `","content":` + sampleContent + `}}}`

	resp := h.do(h.posts, http.MethodPost, "/", body)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("scheduling in the past = %d, want 422", resp.StatusCode)
	}

	var problem httpx.Problem
	decode(t, resp, &problem)
	if !mentions(problem, "not_in_future") {
		t.Errorf("the rejection does not explain the past time: %+v", problem.Errors)
	}
}

func TestSchedulerPublishesDuePosts(t *testing.T) {
	h := newHarness(t)

	future := time.Now().Add(2 * time.Hour).UTC().Format(time.RFC3339)
	body := `{"translations":{"en":{"slug":"scheduled","title":"Scheduled","excerpt":"x",` +
		`"status":"scheduled","scheduled_for":"` + future + `","content":` + sampleContent + `}}}`
	h.createPost(body)

	if resp := h.do(h.public, http.MethodGet, "/posts/scheduled?locale=en", ""); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("a scheduled post was public before its time: %d", resp.StatusCode)
	}

	_, err := h.pool.Exec(t.Context(),
		"UPDATE blog_post_translations SET scheduled_for = now() - interval '1 minute' WHERE slug = 'scheduled'")
	if err != nil {
		t.Fatalf("moving the scheduled time failed: %v", err)
	}

	published, err := h.module.Service.PublishDue(t.Context())
	if err != nil {
		t.Fatalf("PublishDue failed: %v", err)
	}
	if published != 1 {
		t.Fatalf("PublishDue published %d posts, want 1", published)
	}

	resp := h.do(h.public, http.MethodGet, "/posts/scheduled?locale=en", "")
	if resp.StatusCode != http.StatusOK {
		t.Errorf("the due post is still not public: %d", resp.StatusCode)
	}

	var status string
	var publishedAt *time.Time
	err = h.pool.QueryRow(t.Context(),
		"SELECT status, published_at FROM blog_post_translations WHERE slug = 'scheduled'").
		Scan(&status, &publishedAt)
	if err != nil {
		t.Fatalf("reading the published row failed: %v", err)
	}
	if status != "published" {
		t.Errorf("status = %q, want published", status)
	}
	if publishedAt == nil {
		t.Error("published_at was not stamped")
	}
}

func TestEverySaveRecordsARevision(t *testing.T) {
	h := newHarness(t)
	id := h.createPost(postBody("revisions", "First title", "draft", sampleContent, ""))

	update := postBody("revisions", "Second title", "draft", sampleContent, "")
	if resp := h.do(h.posts, http.MethodPut, "/"+id, update); resp.StatusCode != http.StatusOK {
		t.Fatalf("update = %d, want 200", resp.StatusCode)
	}

	var revisions int
	err := h.pool.QueryRow(t.Context(), `
        SELECT count(*) FROM blog_post_revisions r
        JOIN blog_post_translations t ON t.id = r.translation_id
        WHERE t.slug = 'revisions'`).Scan(&revisions)
	if err != nil {
		t.Fatalf("counting revisions failed: %v", err)
	}
	if revisions != 2 {
		t.Errorf("revisions = %d, want 2 (one per save)", revisions)
	}

	var titles []string
	rows, err := h.pool.Query(t.Context(), `
        SELECT r.title FROM blog_post_revisions r
        JOIN blog_post_translations t ON t.id = r.translation_id
        WHERE t.slug = 'revisions' ORDER BY r.created_at`)
	if err != nil {
		t.Fatalf("listing revisions failed: %v", err)
	}
	defer rows.Close()
	for rows.Next() {
		var title string
		if err := rows.Scan(&title); err != nil {
			t.Fatalf("scanning revision failed: %v", err)
		}
		titles = append(titles, title)
	}

	if len(titles) != 2 || titles[0] != "First title" || titles[1] != "Second title" {
		t.Errorf("revision titles = %v, want the history of both saves", titles)
	}
}

func TestPublishedAtSurvivesUpdates(t *testing.T) {
	h := newHarness(t)
	id := h.createPost(postBody("stable", "Stable", "published", sampleContent, ""))

	var first time.Time
	if err := h.pool.QueryRow(t.Context(),
		"SELECT published_at FROM blog_post_translations WHERE slug = 'stable'").Scan(&first); err != nil {
		t.Fatalf("reading published_at failed: %v", err)
	}

	update := postBody("stable", "Stable renamed", "published", sampleContent, "")
	if resp := h.do(h.posts, http.MethodPut, "/"+id, update); resp.StatusCode != http.StatusOK {
		t.Fatalf("update = %d, want 200", resp.StatusCode)
	}

	var second time.Time
	if err := h.pool.QueryRow(t.Context(),
		"SELECT published_at FROM blog_post_translations WHERE slug = 'stable'").Scan(&second); err != nil {
		t.Fatalf("reading published_at failed: %v", err)
	}

	if !first.Equal(second) {
		t.Errorf("published_at moved from %v to %v", first, second)
	}
}

func TestSlugsAreUniquePerLocale(t *testing.T) {
	h := newHarness(t)
	h.createPost(postBody("taken", "First", "draft", sampleContent, ""))

	resp := h.do(h.posts, http.MethodPost, "/", postBody("taken", "Second", "draft", sampleContent, ""))
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("reusing a slug = %d, want 422", resp.StatusCode)
	}
}

func TestPersianPostRoundTrips(t *testing.T) {
	h := newHarness(t)

	body := `{"translations":{"fa":{"slug":"چرا-مونولیت-ماژولار","title":"چرا مونولیت ماژولار",` +
		`"excerpt":"خلاصه‌ای کوتاه","status":"published","content":{"type":"doc","content":[` +
		`{"type":"paragraph","content":[{"type":"text","text":"سلام دنیا"}]}]}}}}`

	h.createPost(body)

	resp := h.do(h.public, http.MethodGet,
		"/posts/"+url.PathEscape("چرا-مونولیت-ماژولار")+"?locale=fa", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET a Persian post = %d, want 200", resp.StatusCode)
	}

	var payload struct {
		Data struct {
			Title       string `json:"title"`
			ContentHTML string `json:"content_html"`
		} `json:"data"`
	}
	decode(t, resp, &payload)

	if payload.Data.Title != "چرا مونولیت ماژولار" {
		t.Errorf("title = %q", payload.Data.Title)
	}
	if !strings.Contains(payload.Data.ContentHTML, "سلام دنیا") {
		t.Errorf("html lost the Persian text: %s", payload.Data.ContentHTML)
	}
}

func TestTagsFilterTheListing(t *testing.T) {
	h := newHarness(t)

	tagResp := h.do(h.tags, http.MethodPost, "/",
		`{"slug":"architecture","names":{"en":"Architecture","fa":"معماری"}}`)
	if tagResp.StatusCode != http.StatusCreated {
		var problem httpx.Problem
		decode(t, tagResp, &problem)
		t.Fatalf("creating a tag = %d (%v), want 201", tagResp.StatusCode, problem.Errors)
	}

	var tag struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	decode(t, tagResp, &tag)

	h.createPost(postBody("tagged", "Tagged", "published", sampleContent,
		`"tag_ids": ["`+tag.Data.ID+`"],`))
	h.createPost(postBody("untagged", "Untagged", "published", sampleContent, ""))

	resp := h.do(h.public, http.MethodGet, "/posts?locale=en&tag=architecture", "")
	var payload struct {
		Data []struct {
			Slug string `json:"slug"`
			Tags []struct {
				Slug string `json:"slug"`
				Name string `json:"name"`
			} `json:"tags"`
		} `json:"data"`
		Meta httpx.Meta `json:"meta"`
	}
	decode(t, resp, &payload)

	if len(payload.Data) != 1 || payload.Data[0].Slug != "tagged" {
		t.Fatalf("tag filter returned %+v, want only the tagged post", payload.Data)
	}
	if payload.Meta.Total != 1 {
		t.Errorf("meta.total = %d, want 1", payload.Meta.Total)
	}
	if len(payload.Data[0].Tags) != 1 || payload.Data[0].Tags[0].Name != "Architecture" {
		t.Errorf("tags = %+v, want the localised tag name", payload.Data[0].Tags)
	}
}

func TestUnknownTagIsRejected(t *testing.T) {
	h := newHarness(t)

	body := postBody("bad-tag", "Bad tag", "draft", sampleContent,
		`"tag_ids": ["11111111-1111-1111-1111-111111111111"],`)

	resp := h.do(h.posts, http.MethodPost, "/", body)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("an unknown tag = %d, want 422", resp.StatusCode)
	}
}

func TestCategoriesAreLocalised(t *testing.T) {
	h := newHarness(t)

	body := `{"display_order":0,"is_visible":true,"translations":{
      "en":{"slug":"engineering","name":"Engineering","description":"Notes"},
      "fa":{"slug":"مهندسی","name":"مهندسی","description":"یادداشت‌ها"}}}`

	resp := h.do(h.categories, http.MethodPost, "/", body)
	if resp.StatusCode != http.StatusCreated {
		var problem httpx.Problem
		decode(t, resp, &problem)
		t.Fatalf("creating a category = %d (%v), want 201", resp.StatusCode, problem.Errors)
	}

	listing := h.do(h.public, http.MethodGet, "/categories?locale=fa", "")
	var payload struct {
		Data []struct {
			Names map[string]string `json:"names"`
			Slugs map[string]string `json:"slugs"`
		} `json:"data"`
	}
	decode(t, listing, &payload)

	if len(payload.Data) != 1 {
		t.Fatalf("categories = %d, want 1", len(payload.Data))
	}
	if payload.Data[0].Names["fa"] != "مهندسی" {
		t.Errorf("persian name = %q", payload.Data[0].Names["fa"])
	}
}

func TestDeletingAPostRemovesItFromPublicListings(t *testing.T) {
	h := newHarness(t)
	id := h.createPost(postBody("temporary", "Temporary", "published", sampleContent, ""))

	if resp := h.do(h.posts, http.MethodDelete, "/"+id, ""); resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete = %d, want 204", resp.StatusCode)
	}
	if resp := h.do(h.public, http.MethodGet, "/posts/temporary?locale=en", ""); resp.StatusCode != http.StatusNotFound {
		t.Errorf("GET a deleted post = %d, want 404", resp.StatusCode)
	}
	if repeat := h.do(h.posts, http.MethodDelete, "/"+id, ""); repeat.StatusCode != http.StatusNotFound {
		t.Errorf("deleting twice = %d, want 404", repeat.StatusCode)
	}
}

func TestMalformedDocumentIsRejected(t *testing.T) {
	h := newHarness(t)

	body := `{"translations":{"en":{"slug":"bad-doc","title":"Bad","excerpt":"x",` +
		`"status":"draft","content":{"type":"paragraph"}}}}`

	resp := h.do(h.posts, http.MethodPost, "/", body)
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("a non-doc root = %d, want 422", resp.StatusCode)
	}
}

func mentions(problem httpx.Problem, code string) bool {
	for _, fieldError := range problem.Errors {
		if fieldError.Code == code {
			return true
		}
	}
	return false
}
