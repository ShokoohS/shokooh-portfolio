package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/analytics/adapters/postgres/analyticsdb"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/analytics/app"
)

type Repository struct {
	queries *analyticsdb.Queries
}

func New(pool *pgxpool.Pool) *Repository {
	return &Repository{queries: analyticsdb.New(pool)}
}

func (r *Repository) Record(ctx context.Context, view app.PageView) error {
	err := r.queries.RecordPageView(ctx, analyticsdb.RecordPageViewParams{
		Path:             view.Path,
		Locale:           view.Locale,
		EntityType:       view.EntityType,
		EntitySlug:       view.EntitySlug,
		VisitorHash:      view.VisitorHash,
		ReferrerHost:     view.ReferrerHost,
		ReferrerCategory: view.ReferrerCategory,
		DeviceClass:      view.DeviceClass,
	})
	if err != nil {
		return fmt.Errorf("insert page view: %w", err)
	}
	return nil
}

func (r *Repository) Summarise(ctx context.Context, from, to time.Time, topPaths int32) (app.Summary, error) {
	totals, err := r.queries.SummariseRange(ctx, analyticsdb.SummariseRangeParams{
		FromTime: from,
		ToTime:   to,
	})
	if err != nil {
		return app.Summary{}, fmt.Errorf("summarise page views: %w", err)
	}

	summary := app.Summary{
		Views:     totals.Views,
		Visitors:  totals.Visitors,
		TopPaths:  []app.PathCount{},
		ByDay:     []app.DayCount{},
		Referrers: []app.ReferrerStat{},
	}

	paths, err := r.queries.TopPaths(ctx, analyticsdb.TopPathsParams{
		FromTime:    from,
		ToTime:      to,
		ResultLimit: topPaths,
	})
	if err != nil {
		return app.Summary{}, fmt.Errorf("select top paths: %w", err)
	}
	for i := range paths {
		summary.TopPaths = append(summary.TopPaths, app.PathCount{
			Path:     paths[i].Path,
			Locale:   paths[i].Locale,
			Views:    paths[i].Views,
			Visitors: paths[i].Visitors,
		})
	}

	days, err := r.queries.ViewsByDay(ctx, analyticsdb.ViewsByDayParams{
		FromTime: from,
		ToTime:   to,
	})
	if err != nil {
		return app.Summary{}, fmt.Errorf("select views by day: %w", err)
	}
	for i := range days {
		summary.ByDay = append(summary.ByDay, app.DayCount{
			Day:      days[i].Day,
			Views:    days[i].Views,
			Visitors: days[i].Visitors,
		})
	}

	referrers, err := r.queries.ReferrerBreakdown(ctx, analyticsdb.ReferrerBreakdownParams{
		FromTime: from,
		ToTime:   to,
	})
	if err != nil {
		return app.Summary{}, fmt.Errorf("select referrer breakdown: %w", err)
	}
	for i := range referrers {
		summary.Referrers = append(summary.Referrers, app.ReferrerStat{
			Category: referrers[i].ReferrerCategory,
			Views:    referrers[i].Views,
		})
	}

	return summary, nil
}

func (r *Repository) RollUp(ctx context.Context, from, to time.Time) error {
	err := r.queries.RollUpDay(ctx, analyticsdb.RollUpDayParams{FromTime: from, ToTime: to})
	if err != nil {
		return fmt.Errorf("roll up page views: %w", err)
	}
	return nil
}

func (r *Repository) DeleteOlderThan(ctx context.Context, cutoff time.Time) (int64, error) {
	removed, err := r.queries.DeleteOldPageViews(ctx, cutoff)
	if err != nil {
		return 0, fmt.Errorf("delete old page views: %w", err)
	}
	return removed, nil
}
