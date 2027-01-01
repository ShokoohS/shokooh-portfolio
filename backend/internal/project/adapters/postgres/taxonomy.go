package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/kernel"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/project/adapters/postgres/projectdb"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/project/app"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/project/domain"
)

func (r *Repository) List(ctx context.Context, usage *string, onlyVisible bool) ([]app.TechnologyView, error) {
	rows, err := r.queries.ListTechnologies(ctx, projectdb.ListTechnologiesParams{
		UsageContext: usage,
		OnlyVisible:  pgtype.Bool{Bool: onlyVisible, Valid: true},
	})
	if err != nil {
		return nil, fmt.Errorf("select technologies: %w", err)
	}

	technologies := make([]app.TechnologyView, 0, len(rows))
	for i := range rows {
		technologies = append(technologies, app.TechnologyView{
			ID:      rows[i].ID,
			Slug:    rows[i].Slug,
			Name:    rows[i].Name,
			IconKey: rows[i].IconKey,
			Usage:   rows[i].UsageContext,
		})
	}
	return technologies, nil
}

func (r *Repository) TechnologyByID(ctx context.Context, id uuid.UUID) (domain.Technology, error) {
	row, err := r.queries.GetTechnologyByID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Technology{}, kernel.ErrNotFound
		}
		return domain.Technology{}, fmt.Errorf("select technology: %w", err)
	}

	slug, err := kernel.NewSlug(row.Slug)
	if err != nil {
		return domain.Technology{}, fmt.Errorf("technology %s: %w", row.ID, err)
	}
	usage, err := domain.ParseTechnologyUsage(row.UsageContext)
	if err != nil {
		return domain.Technology{}, fmt.Errorf("technology %s: %w", row.ID, err)
	}

	return domain.Technology{
		ID:           row.ID,
		Slug:         slug,
		Name:         row.Name,
		IconKey:      row.IconKey,
		Usage:        usage,
		DisplayOrder: int(row.DisplayOrder),
		IsVisible:    row.IsVisible,
	}, nil
}

func (r *Repository) SaveTechnology(ctx context.Context, technology domain.Technology, isNew bool) error {
	params := projectdb.CreateTechnologyParams{
		ID:           technology.ID,
		Slug:         technology.Slug.String(),
		Name:         technology.Name,
		IconKey:      technology.IconKey,
		UsageContext: technology.Usage.String(),
		DisplayOrder: kernel.ToInt32(technology.DisplayOrder),
		IsVisible:    technology.IsVisible,
	}

	if isNew {
		if _, err := r.queries.CreateTechnology(ctx, params); err != nil {
			return wrapUnique(err, "insert technology")
		}
		return nil
	}

	if _, err := r.queries.UpdateTechnology(ctx, projectdb.UpdateTechnologyParams(params)); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return kernel.ErrNotFound
		}
		return wrapUnique(err, "update technology")
	}
	return nil
}

func (r *Repository) DeleteTechnology(ctx context.Context, id uuid.UUID) error {
	removed, err := r.queries.DeleteTechnology(ctx, id)
	if err != nil {
		return fmt.Errorf("delete technology: %w", err)
	}
	if removed == 0 {
		return kernel.ErrNotFound
	}
	return nil
}

func (r *Repository) AllTechnologiesExist(ctx context.Context, ids []uuid.UUID) (bool, error) {
	if len(ids) == 0 {
		return true, nil
	}
	found, err := r.queries.CountTechnologiesByIDs(ctx, ids)
	if err != nil {
		return false, fmt.Errorf("count technologies: %w", err)
	}
	return found == int64(len(ids)), nil
}

func (r *Repository) ListCategories(ctx context.Context, locale *string, onlyVisible bool) ([]app.CategoryView, error) {
	rows, err := r.queries.ListProjectCategories(ctx, projectdb.ListProjectCategoriesParams{
		Locale:      locale,
		OnlyVisible: pgtype.Bool{Bool: onlyVisible, Valid: true},
	})
	if err != nil {
		return nil, fmt.Errorf("select project categories: %w", err)
	}

	order := make([]uuid.UUID, 0, len(rows))
	byID := make(map[uuid.UUID]*app.CategoryView, len(rows))

	for i := range rows {
		view, found := byID[rows[i].ID]
		if !found {
			view = &app.CategoryView{
				ID:           rows[i].ID,
				Slug:         rows[i].Slug,
				DisplayOrder: int(rows[i].DisplayOrder),
				IsVisible:    rows[i].IsVisible,
				Names:        map[string]string{},
				Descriptions: map[string]string{},
			}
			byID[rows[i].ID] = view
			order = append(order, rows[i].ID)
		}
		if rows[i].Locale != nil && rows[i].Name != nil {
			view.Names[*rows[i].Locale] = *rows[i].Name
			if rows[i].Description != nil {
				view.Descriptions[*rows[i].Locale] = *rows[i].Description
			}
		}
	}

	categories := make([]app.CategoryView, 0, len(order))
	for _, id := range order {
		categories = append(categories, *byID[id])
	}
	return categories, nil
}

func (r *Repository) CategoryExists(ctx context.Context, id uuid.UUID) (bool, error) {
	if _, err := r.queries.GetProjectCategoryByID(ctx, id); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		return false, fmt.Errorf("select project category: %w", err)
	}
	return true, nil
}

func (r *Repository) SaveCategory(ctx context.Context, category app.CategoryView, isNew bool) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin category transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	queries := r.queries.WithTx(tx)

	params := projectdb.CreateProjectCategoryParams{
		ID:           category.ID,
		Slug:         category.Slug,
		DisplayOrder: kernel.ToInt32(category.DisplayOrder),
		IsVisible:    category.IsVisible,
	}

	if isNew {
		if _, err := queries.CreateProjectCategory(ctx, params); err != nil {
			return wrapUnique(err, "insert project category")
		}
	} else {
		if _, err := queries.UpdateProjectCategory(ctx, projectdb.UpdateProjectCategoryParams(params)); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return kernel.ErrNotFound
			}
			return wrapUnique(err, "update project category")
		}
	}

	keepLocales := make([]string, 0, len(category.Names))
	for locale, name := range category.Names {
		description := category.Descriptions[locale]
		var descriptionPtr *string
		if description != "" {
			descriptionPtr = &description
		}

		if err := queries.UpsertProjectCategoryTranslation(ctx, projectdb.UpsertProjectCategoryTranslationParams{
			CategoryID:  category.ID,
			Locale:      locale,
			Name:        name,
			Description: descriptionPtr,
		}); err != nil {
			return fmt.Errorf("upsert project category translation: %w", err)
		}
		keepLocales = append(keepLocales, locale)
	}

	if err := queries.DeleteProjectCategoryTranslationsExcept(ctx, projectdb.DeleteProjectCategoryTranslationsExceptParams{
		CategoryID:  category.ID,
		KeepLocales: keepLocales,
	}); err != nil {
		return fmt.Errorf("prune project category translations: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit category transaction: %w", err)
	}
	return nil
}

func (r *Repository) DeleteCategory(ctx context.Context, id uuid.UUID) error {
	removed, err := r.queries.DeleteProjectCategory(ctx, id)
	if err != nil {
		return fmt.Errorf("delete project category: %w", err)
	}
	if removed == 0 {
		return kernel.ErrNotFound
	}
	return nil
}
