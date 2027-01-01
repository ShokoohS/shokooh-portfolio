package postgres

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/blog/adapters/postgres/blogdb"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/blog/app"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/kernel"
)

func (r *Repository) ListCategories(ctx context.Context, locale *string, onlyVisible bool) ([]app.CategoryView, error) {
	rows, err := r.queries.ListBlogCategories(ctx, blogdb.ListBlogCategoriesParams{
		Locale:      locale,
		OnlyVisible: optionalBool(onlyVisible),
	})
	if err != nil {
		return nil, fmt.Errorf("select blog categories: %w", err)
	}

	order := make([]uuid.UUID, 0, len(rows))
	byID := make(map[uuid.UUID]*app.CategoryView, len(rows))

	for i := range rows {
		view, found := byID[rows[i].ID]
		if !found {
			view = &app.CategoryView{
				ID:           rows[i].ID,
				DisplayOrder: int(rows[i].DisplayOrder),
				IsVisible:    rows[i].IsVisible,
				Slugs:        map[string]string{},
				Names:        map[string]string{},
				Descriptions: map[string]string{},
			}
			byID[rows[i].ID] = view
			order = append(order, rows[i].ID)
		}

		if rows[i].Locale != nil && rows[i].Name != nil && rows[i].Slug != nil {
			view.Slugs[*rows[i].Locale] = *rows[i].Slug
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

func (r *Repository) SaveCategory(ctx context.Context, category app.CategoryView, isNew bool) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin blog category transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	queries := r.queries.WithTx(tx)

	params := blogdb.CreateBlogCategoryParams{
		ID:           category.ID,
		DisplayOrder: kernel.ToInt32(category.DisplayOrder),
		IsVisible:    category.IsVisible,
	}

	if isNew {
		if _, err := queries.CreateBlogCategory(ctx, params); err != nil {
			return wrapUnique(err, "insert blog category")
		}
	} else {
		if _, err := queries.UpdateBlogCategory(ctx, blogdb.UpdateBlogCategoryParams(params)); err != nil {
			return wrapUnique(err, "update blog category")
		}
	}

	keepLocales := make([]string, 0, len(category.Names))
	for locale, name := range category.Names {
		if err := queries.UpsertBlogCategoryTranslation(ctx, blogdb.UpsertBlogCategoryTranslationParams{
			CategoryID:  category.ID,
			Locale:      locale,
			Slug:        category.Slugs[locale],
			Name:        name,
			Description: category.Descriptions[locale],
		}); err != nil {
			return wrapUnique(err, "upsert blog category translation")
		}
		keepLocales = append(keepLocales, locale)
	}

	if err := queries.DeleteBlogCategoryTranslationsExcept(ctx, blogdb.DeleteBlogCategoryTranslationsExceptParams{
		CategoryID:  category.ID,
		KeepLocales: keepLocales,
	}); err != nil {
		return fmt.Errorf("prune blog category translations: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit blog category transaction: %w", err)
	}
	return nil
}

func (r *Repository) DeleteCategory(ctx context.Context, id uuid.UUID) error {
	removed, err := r.queries.DeleteBlogCategory(ctx, id)
	if err != nil {
		return fmt.Errorf("delete blog category: %w", err)
	}
	if removed == 0 {
		return kernel.ErrNotFound
	}
	return nil
}

func (r *Repository) ListTags(ctx context.Context) ([]app.TagDetail, error) {
	rows, err := r.queries.ListBlogTags(ctx)
	if err != nil {
		return nil, fmt.Errorf("select blog tags: %w", err)
	}

	order := make([]uuid.UUID, 0, len(rows))
	byID := make(map[uuid.UUID]*app.TagDetail, len(rows))

	for i := range rows {
		tag, found := byID[rows[i].ID]
		if !found {
			tag = &app.TagDetail{ID: rows[i].ID, Slug: rows[i].Slug, Names: map[string]string{}}
			byID[rows[i].ID] = tag
			order = append(order, rows[i].ID)
		}
		if rows[i].Locale != nil && rows[i].Name != nil {
			tag.Names[*rows[i].Locale] = *rows[i].Name
		}
	}

	tags := make([]app.TagDetail, 0, len(order))
	for _, id := range order {
		tags = append(tags, *byID[id])
	}
	return tags, nil
}

func (r *Repository) SaveTag(ctx context.Context, tag app.TagDetail) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin blog tag transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	queries := r.queries.WithTx(tx)

	if _, err := queries.CreateBlogTag(ctx, blogdb.CreateBlogTagParams{
		ID:   tag.ID,
		Slug: tag.Slug,
	}); err != nil {
		return wrapUnique(err, "insert blog tag")
	}

	for locale, name := range tag.Names {
		if err := queries.UpsertBlogTagTranslation(ctx, blogdb.UpsertBlogTagTranslationParams{
			TagID:  tag.ID,
			Locale: locale,
			Name:   name,
		}); err != nil {
			return fmt.Errorf("upsert blog tag translation: %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit blog tag transaction: %w", err)
	}
	return nil
}

func (r *Repository) DeleteTag(ctx context.Context, id uuid.UUID) error {
	removed, err := r.queries.DeleteBlogTag(ctx, id)
	if err != nil {
		return fmt.Errorf("delete blog tag: %w", err)
	}
	if removed == 0 {
		return kernel.ErrNotFound
	}
	return nil
}
