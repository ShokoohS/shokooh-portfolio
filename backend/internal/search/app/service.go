package app

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/kernel"
)

const (
	cachePrefix = "public:search:"
	cacheTTL    = 5 * time.Minute

	DefaultLimit  = 10
	MaxLimit      = 50
	MinQueryRunes = 2
)

type Hit struct {
	Type           string  `json:"type"`
	Slug           string  `json:"slug"`
	Title          string  `json:"title"`
	Summary        string  `json:"summary"`
	ReadingMinutes *int    `json:"reading_minutes,omitempty"`
	Score          float32 `json:"score"`
}

type Results struct {
	Query    string `json:"query"`
	Locale   string `json:"locale"`
	Projects []Hit  `json:"projects"`
	Posts    []Hit  `json:"posts"`
	Total    int    `json:"total"`
}

type Repository interface {
	SearchProjects(ctx context.Context, locale kernel.Locale, query string, limit int32) ([]Hit, error)
	SearchPosts(ctx context.Context, locale kernel.Locale, query string, limit int32) ([]Hit, error)
}

type Cache interface {
	GetJSON(ctx context.Context, key string, target any) bool
	SetJSON(ctx context.Context, key string, value any, ttl time.Duration)
	InvalidatePrefix(ctx context.Context, prefix string)
}

type Service struct {
	repository Repository
	cache      Cache
	log        *slog.Logger
}

func NewService(repository Repository, cache Cache, log *slog.Logger) *Service {
	return &Service{repository: repository, cache: cache, log: log}
}

type Query struct {
	Raw    string
	Locale kernel.Locale
	Kind   string
	Limit  int
}

func (s *Service) Search(ctx context.Context, query Query) (Results, error) {
	normalised := kernel.NormaliseForSearch(query.Raw)

	if len([]rune(normalised)) < MinQueryRunes {
		return Results{}, kernel.ValidationError{
			Field:   "q",
			Code:    "too_short",
			Message: "the search term must be at least two characters",
		}
	}

	limit := query.Limit
	if limit < 1 || limit > MaxLimit {
		limit = DefaultLimit
	}

	key := fmt.Sprintf("%s%s:%s:%s:%d", cachePrefix, query.Locale, query.Kind, normalised, limit)

	var cached Results
	if s.cache.GetJSON(ctx, key, &cached) {
		return cached, nil
	}

	results := Results{
		Query:    query.Raw,
		Locale:   query.Locale.String(),
		Projects: []Hit{},
		Posts:    []Hit{},
	}

	if query.Kind == "" || query.Kind == "project" {
		projects, err := s.repository.SearchProjects(ctx, query.Locale, normalised, kernel.ToInt32(limit))
		if err != nil {
			return Results{}, fmt.Errorf("search projects: %w", err)
		}
		results.Projects = projects
	}

	if query.Kind == "" || query.Kind == "post" {
		posts, err := s.repository.SearchPosts(ctx, query.Locale, normalised, kernel.ToInt32(limit))
		if err != nil {
			return Results{}, fmt.Errorf("search posts: %w", err)
		}
		results.Posts = posts
	}

	results.Total = len(results.Projects) + len(results.Posts)

	s.cache.SetJSON(ctx, key, results, cacheTTL)
	return results, nil
}
