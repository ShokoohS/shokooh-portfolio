package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/platform/config"
)

const (
	apiBase     = "https://api.github.com"
	cacheKey    = "github:repositories"
	staleKey    = "github:repositories:stale"
	staleTTL    = 7 * 24 * time.Hour
	httpTimeout = 8 * time.Second
	maxPerPage  = 100
)

var ErrNotConfigured = errors.New("github: no username is configured")

type Repository struct {
	Name        string    `json:"name"`
	FullName    string    `json:"full_name"`
	Description string    `json:"description"`
	URL         string    `json:"url"`
	Homepage    string    `json:"homepage,omitempty"`
	Language    string    `json:"language,omitempty"`
	Stars       int       `json:"stars"`
	Forks       int       `json:"forks"`
	Topics      []string  `json:"topics"`
	IsFork      bool      `json:"is_fork"`
	IsArchived  bool      `json:"is_archived"`
	PushedAt    time.Time `json:"pushed_at"`
}

type Response struct {
	Repositories []Repository `json:"repositories"`
	FetchedAt    time.Time    `json:"fetched_at"`
	Stale        bool         `json:"stale"`
	Degraded     bool         `json:"degraded"`
}

type Cache interface {
	GetJSON(ctx context.Context, key string, target any) bool
	SetJSON(ctx context.Context, key string, value any, ttl time.Duration)
	InvalidatePrefix(ctx context.Context, prefix string)
}

type Client struct {
	cfg     config.GitHub
	cache   Cache
	http    *http.Client
	log     *slog.Logger
	now     func() time.Time
	baseURL string
}

func NewClient(cfg config.GitHub, cache Cache, log *slog.Logger) *Client {
	return &Client{
		cfg:     cfg,
		cache:   cache,
		http:    &http.Client{Timeout: httpTimeout},
		log:     log,
		now:     time.Now,
		baseURL: apiBase,
	}
}

func (c *Client) Enabled() bool { return strings.TrimSpace(c.cfg.Username) != "" }

func (c *Client) Repositories(ctx context.Context) (Response, error) {
	if !c.Enabled() {
		return Response{}, ErrNotConfigured
	}

	var cached Response
	if c.cache.GetJSON(ctx, cacheKey, &cached) {
		return cached, nil
	}

	repositories, err := c.fetch(ctx)
	if err != nil {
		return c.fallback(ctx, err)
	}

	response := Response{Repositories: repositories, FetchedAt: c.now()}

	c.cache.SetJSON(ctx, cacheKey, response, c.cfg.CacheTTL)
	c.cache.SetJSON(ctx, staleKey, response, staleTTL)

	return response, nil
}

func (c *Client) fallback(ctx context.Context, cause error) (Response, error) {
	var stale Response
	if c.cache.GetJSON(ctx, staleKey, &stale) {
		c.log.Warn("serving stale GitHub data after a failed refresh",
			slog.String("error", cause.Error()),
			slog.Time("fetched_at", stale.FetchedAt))
		stale.Stale = true
		return stale, nil
	}

	c.log.Warn("GitHub is unreachable and nothing is cached; returning an empty list",
		slog.String("error", cause.Error()))

	return Response{Repositories: []Repository{}, FetchedAt: c.now(), Degraded: true}, nil
}

type apiRepository struct {
	Name        string    `json:"name"`
	FullName    string    `json:"full_name"`
	Description *string   `json:"description"`
	HTMLURL     string    `json:"html_url"`
	Homepage    *string   `json:"homepage"`
	Language    *string   `json:"language"`
	Stars       int       `json:"stargazers_count"`
	Forks       int       `json:"forks_count"`
	Topics      []string  `json:"topics"`
	Fork        bool      `json:"fork"`
	Archived    bool      `json:"archived"`
	Private     bool      `json:"private"`
	PushedAt    time.Time `json:"pushed_at"`
}

func (c *Client) fetch(ctx context.Context) ([]Repository, error) {
	endpoint := fmt.Sprintf("%s/users/%s/repos?per_page=%d&sort=pushed&type=owner",
		c.baseURL, c.cfg.Username, maxPerPage)

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, http.NoBody)
	if err != nil {
		return nil, fmt.Errorf("build GitHub request: %w", err)
	}

	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	request.Header.Set("User-Agent", "shokooh-portfolio")
	if c.cfg.Token != "" {
		request.Header.Set("Authorization", "Bearer "+c.cfg.Token)
	}

	response, err := c.http.Do(request)
	if err != nil {
		return nil, fmt.Errorf("call GitHub: %w", err)
	}
	defer func() { _ = response.Body.Close() }()

	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub returned %d", response.StatusCode)
	}

	var payload []apiRepository
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		return nil, fmt.Errorf("decode GitHub response: %w", err)
	}

	repositories := make([]Repository, 0, len(payload))
	for i := range payload {
		if payload[i].Private {
			continue
		}
		repositories = append(repositories, toRepository(payload[i]))
	}

	sort.Slice(repositories, func(a, b int) bool {
		if repositories[a].Stars != repositories[b].Stars {
			return repositories[a].Stars > repositories[b].Stars
		}
		return repositories[a].PushedAt.After(repositories[b].PushedAt)
	})

	return repositories, nil
}

func toRepository(source apiRepository) Repository {
	repository := Repository{
		Name:       source.Name,
		FullName:   source.FullName,
		URL:        source.HTMLURL,
		Stars:      source.Stars,
		Forks:      source.Forks,
		Topics:     source.Topics,
		IsFork:     source.Fork,
		IsArchived: source.Archived,
		PushedAt:   source.PushedAt,
	}
	if source.Description != nil {
		repository.Description = *source.Description
	}
	if source.Homepage != nil {
		repository.Homepage = *source.Homepage
	}
	if source.Language != nil {
		repository.Language = *source.Language
	}
	if repository.Topics == nil {
		repository.Topics = []string{}
	}
	return repository
}
