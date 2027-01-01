package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/kernel"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/search/adapters/postgres/searchdb"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/search/app"
)

type Repository struct {
	queries *searchdb.Queries
}

func New(pool *pgxpool.Pool) *Repository {
	return &Repository{queries: searchdb.New(pool)}
}

func (r *Repository) SearchProjects(ctx context.Context, locale kernel.Locale, query string, limit int32) ([]app.Hit, error) {
	rows, err := r.queries.SearchProjects(ctx, searchdb.SearchProjectsParams{
		Query:       query,
		Locale:      locale.String(),
		ResultLimit: limit,
	})
	if err != nil {
		return nil, fmt.Errorf("select matching projects: %w", err)
	}

	hits := make([]app.Hit, 0, len(rows))
	for i := range rows {
		hits = append(hits, app.Hit{
			Type:    "project",
			Slug:    rows[i].Slug,
			Title:   rows[i].Title,
			Summary: rows[i].Summary,
			Score:   score(rows[i].Rank, rows[i].Closeness),
		})
	}
	return hits, nil
}

func (r *Repository) SearchPosts(ctx context.Context, locale kernel.Locale, query string, limit int32) ([]app.Hit, error) {
	rows, err := r.queries.SearchPosts(ctx, searchdb.SearchPostsParams{
		Query:       query,
		Locale:      locale.String(),
		ResultLimit: limit,
	})
	if err != nil {
		return nil, fmt.Errorf("select matching posts: %w", err)
	}

	hits := make([]app.Hit, 0, len(rows))
	for i := range rows {
		minutes := int(rows[i].ReadingMinutes)
		hits = append(hits, app.Hit{
			Type:           "post",
			Slug:           rows[i].Slug,
			Title:          rows[i].Title,
			Summary:        rows[i].Excerpt,
			ReadingMinutes: &minutes,
			Score:          score(rows[i].Rank, rows[i].Closeness),
		})
	}
	return hits, nil
}

func score(rank, closeness float32) float32 {
	if rank > 0 {
		return rank
	}
	return closeness / 10
}
