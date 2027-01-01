package analytics_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/analytics"
	analyticsapp "github.com/shokoohs/shokooh-portfolio/backend/internal/analytics/app"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/kernel"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/httpx"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/testsupport"
)

type harness struct {
	t      *testing.T
	pool   *pgxpool.Pool
	public *httptest.Server
	admin  *httptest.Server
	module *analytics.Module
}

func newHarness(t *testing.T, enabled bool) *harness {
	t.Helper()

	pool := testsupport.Analytics(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))

	module := analytics.New(analytics.Dependencies{
		Pool: pool,
		Config: analyticsapp.Config{
			Enabled:       enabled,
			Salt:          []byte("analytics-test-salt"),
			RetentionDays: 180,
			PublicHost:    "portfolio.example",
		},
		DefaultLocale: kernel.LocaleEnglish,
		Logger:        log,
	})

	wrap := func(handler http.Handler) *httptest.Server {
		server := httptest.NewServer(httpx.RequestID(httpx.WithLogger(log)(httpx.ClientIP(nil)(handler))))
		t.Cleanup(server.Close)
		return server
	}

	return &harness{
		t:      t,
		pool:   pool,
		public: wrap(module.PublicRoutes()),
		admin:  wrap(module.AdminRoutes()),
		module: module,
	}
}

func (h *harness) collect(body, userAgent string) *http.Response {
	h.t.Helper()

	req, err := http.NewRequestWithContext(h.t.Context(), http.MethodPost,
		h.public.URL+"/collect", strings.NewReader(body))
	if err != nil {
		h.t.Fatalf("building request failed: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if userAgent != "" {
		req.Header.Set("User-Agent", userAgent)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Fatalf("collect failed: %v", err)
	}
	h.t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

func (h *harness) summary() *http.Response {
	h.t.Helper()

	req, err := http.NewRequestWithContext(h.t.Context(), http.MethodGet, h.admin.URL+"/", http.NoBody)
	if err != nil {
		h.t.Fatalf("building request failed: %v", err)
	}

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		h.t.Fatalf("summary failed: %v", err)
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

const chrome = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/120 Safari/537.36"

func TestPageViewIsRecordedWithoutStoringTheAddress(t *testing.T) {
	h := newHarness(t, true)

	resp := h.collect(`{"path":"/en/projects","locale":"en","referrer":"https://www.google.com/"}`, chrome)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("collect = %d, want 202", resp.StatusCode)
	}

	var path, category, device string
	var visitorHash []byte
	err := h.pool.QueryRow(t.Context(),
		"SELECT path, referrer_category, device_class, visitor_hash FROM page_views").
		Scan(&path, &category, &device, &visitorHash)
	if err != nil {
		t.Fatalf("reading the page view failed: %v", err)
	}

	if path != "/en/projects" {
		t.Errorf("path = %q", path)
	}
	if category != "search" {
		t.Errorf("referrer_category = %q, want search", category)
	}
	if device != "desktop" {
		t.Errorf("device_class = %q, want desktop", device)
	}
	if len(visitorHash) != 16 {
		t.Errorf("visitor_hash is %d bytes, want 16", len(visitorHash))
	}
	if strings.Contains(string(visitorHash), "127.0.0.1") {
		t.Error("the raw client address was stored")
	}
}

func TestQueryStringsAndFragmentsAreStripped(t *testing.T) {
	h := newHarness(t, true)

	h.collect(`{"path":"/en/projects?utm_source=newsletter&token=secret#top","locale":"en"}`, chrome)

	var path string
	if err := h.pool.QueryRow(t.Context(), "SELECT path FROM page_views").Scan(&path); err != nil {
		t.Fatalf("reading the page view failed: %v", err)
	}
	if path != "/en/projects" {
		t.Errorf("path = %q, want the query string and fragment removed", path)
	}
	if strings.Contains(path, "secret") {
		t.Error("a query parameter was retained")
	}
}

func TestBotsAreClassifiedAndExcludedFromTotals(t *testing.T) {
	h := newHarness(t, true)

	h.collect(`{"path":"/en","locale":"en"}`, chrome)
	h.collect(`{"path":"/en","locale":"en"}`, "Googlebot/2.1 (+http://www.google.com/bot.html)")

	var bots int
	if err := h.pool.QueryRow(t.Context(),
		"SELECT count(*) FROM page_views WHERE device_class = 'bot'").Scan(&bots); err != nil {
		t.Fatalf("counting bots failed: %v", err)
	}
	if bots != 1 {
		t.Errorf("bot rows = %d, want 1", bots)
	}

	var payload struct {
		Data analyticsapp.Summary `json:"data"`
	}
	decode(t, h.summary(), &payload)

	if payload.Data.Views != 1 {
		t.Errorf("views = %d, want 1; bot traffic must not count", payload.Data.Views)
	}
}

func TestReferrerCategories(t *testing.T) {
	h := newHarness(t, true)

	cases := map[string]string{
		"":                              "direct",
		"https://www.bing.com/search":   "search",
		"https://www.linkedin.com/in/x": "social",
		"https://portfolio.example/en":  "internal",
		"https://some.blog/post":        "other",
	}

	for referrer, want := range cases {
		t.Run(want, func(t *testing.T) {
			if _, err := h.pool.Exec(t.Context(), "DELETE FROM page_views"); err != nil {
				t.Fatalf("clearing page views failed: %v", err)
			}

			h.collect(`{"path":"/en","locale":"en","referrer":"`+referrer+`"}`, chrome)

			var category string
			if err := h.pool.QueryRow(t.Context(),
				"SELECT referrer_category FROM page_views").Scan(&category); err != nil {
				t.Fatalf("reading the category failed: %v", err)
			}
			if category != want {
				t.Errorf("referrer %q classified as %q, want %q", referrer, category, want)
			}
		})
	}
}

func TestRepeatVisitsFromOneClientCountAsOneVisitor(t *testing.T) {
	h := newHarness(t, true)

	for range 3 {
		h.collect(`{"path":"/en","locale":"en"}`, chrome)
	}
	h.collect(`{"path":"/en","locale":"en"}`, "Mozilla/5.0 (iPhone) Mobile Safari")

	var payload struct {
		Data analyticsapp.Summary `json:"data"`
	}
	decode(t, h.summary(), &payload)

	if payload.Data.Views != 4 {
		t.Errorf("views = %d, want 4", payload.Data.Views)
	}
	if payload.Data.Visitors != 2 {
		t.Errorf("visitors = %d, want 2", payload.Data.Visitors)
	}
}

func TestSummaryCarriesTopPathsAndReferrers(t *testing.T) {
	h := newHarness(t, true)

	h.collect(`{"path":"/en/projects","locale":"en"}`, chrome)
	h.collect(`{"path":"/en/projects","locale":"en"}`, "Mozilla/5.0 (iPhone) Mobile Safari")
	h.collect(`{"path":"/en/blog","locale":"en","referrer":"https://news.ycombinator.com/"}`, chrome)

	var payload struct {
		Data analyticsapp.Summary `json:"data"`
	}
	decode(t, h.summary(), &payload)

	if len(payload.Data.TopPaths) < 2 {
		t.Fatalf("top paths = %d, want at least 2", len(payload.Data.TopPaths))
	}
	if payload.Data.TopPaths[0].Path != "/en/projects" {
		t.Errorf("the busiest path is %q, want /en/projects", payload.Data.TopPaths[0].Path)
	}
	if len(payload.Data.ByDay) == 0 {
		t.Error("the summary carries no daily breakdown")
	}

	categories := map[string]int64{}
	for _, referrer := range payload.Data.Referrers {
		categories[referrer.Category] = referrer.Views
	}
	if categories["social"] != 1 {
		t.Errorf("social referrals = %d, want 1", categories["social"])
	}
}

func TestCollectionIsANoOpWhenDisabled(t *testing.T) {
	h := newHarness(t, false)

	resp := h.collect(`{"path":"/en","locale":"en"}`, chrome)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("collect = %d, want 202 even when analytics are off", resp.StatusCode)
	}

	var stored int
	if err := h.pool.QueryRow(t.Context(), "SELECT count(*) FROM page_views").Scan(&stored); err != nil {
		t.Fatalf("counting page views failed: %v", err)
	}
	if stored != 0 {
		t.Errorf("page views = %d, want 0 when analytics are disabled", stored)
	}
}

func TestRetentionRemovesOldRowsAndRollsUp(t *testing.T) {
	h := newHarness(t, true)

	h.collect(`{"path":"/en","locale":"en"}`, chrome)

	_, err := h.pool.Exec(t.Context(),
		"UPDATE page_views SET occurred_at = now() - interval '400 days'")
	if err != nil {
		t.Fatalf("ageing the page view failed: %v", err)
	}

	if err := h.module.Service.Maintain(t.Context()); err != nil {
		t.Fatalf("Maintain failed: %v", err)
	}

	var remaining int
	if err := h.pool.QueryRow(t.Context(), "SELECT count(*) FROM page_views").Scan(&remaining); err != nil {
		t.Fatalf("counting page views failed: %v", err)
	}
	if remaining != 0 {
		t.Errorf("page views = %d, want 0 after retention", remaining)
	}
}

func TestRollUpAggregatesYesterday(t *testing.T) {
	h := newHarness(t, true)

	h.collect(`{"path":"/en","locale":"en"}`, chrome)
	h.collect(`{"path":"/en","locale":"en"}`, "Mozilla/5.0 (iPhone) Mobile Safari")

	yesterday := time.Now().UTC().Add(-24 * time.Hour)
	if _, err := h.pool.Exec(t.Context(),
		"UPDATE page_views SET occurred_at = $1", yesterday); err != nil {
		t.Fatalf("ageing the page views failed: %v", err)
	}

	if err := h.module.Service.Maintain(t.Context()); err != nil {
		t.Fatalf("Maintain failed: %v", err)
	}

	var views, visitors int
	err := h.pool.QueryRow(t.Context(),
		"SELECT views, unique_visitors FROM analytics_daily WHERE path = '/en'").Scan(&views, &visitors)
	if err != nil {
		t.Fatalf("reading the rollup failed: %v", err)
	}
	if views != 2 {
		t.Errorf("rolled-up views = %d, want 2", views)
	}
	if visitors != 2 {
		t.Errorf("rolled-up visitors = %d, want 2", visitors)
	}
}
