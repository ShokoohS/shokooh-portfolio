package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shokoohs/shokooh-portfolio/backend/internal/blog/adapters/postgres/blogdb"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/blog/app"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/blog/domain"
	"github.com/shokoohs/shokooh-portfolio/backend/internal/kernel"
)

const uniqueViolation = "23505"

type Repository struct {
	pool    *pgxpool.Pool
	queries *blogdb.Queries
}

func New(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool, queries: blogdb.New(pool)}
}

func (r *Repository) ListPublished(ctx context.Context, query app.PublicQuery) ([]app.PostSummary, int64, error) {
	rows, err := r.queries.ListPublishedPosts(ctx, blogdb.ListPublishedPostsParams{
		Locale:       query.Locale.String(),
		CategorySlug: query.CategorySlug,
		TagSlug:      query.TagSlug,
		PageLimit:    kernel.ToInt32(query.PerPage),
		PageOffset:   kernel.ToInt32((query.Page - 1) * query.PerPage),
	})
	if err != nil {
		return nil, 0, fmt.Errorf("select published posts: %w", err)
	}

	total, err := r.queries.CountPublishedPosts(ctx, blogdb.CountPublishedPostsParams{
		Locale:       query.Locale.String(),
		CategorySlug: query.CategorySlug,
		TagSlug:      query.TagSlug,
	})
	if err != nil {
		return nil, 0, fmt.Errorf("count published posts: %w", err)
	}

	summaries := make([]app.PostSummary, 0, len(rows))
	ids := make([]uuid.UUID, 0, len(rows))
	for i := range rows {
		summaries = append(summaries, app.PostSummary{
			ID:             rows[i].ID,
			Slug:           rows[i].Slug,
			Title:          rows[i].Title,
			Excerpt:        rows[i].Excerpt,
			IsFeatured:     rows[i].IsFeatured,
			ReadingMinutes: int(rows[i].ReadingMinutes),
			WordCount:      int(rows[i].WordCount),
			PublishedAt:    rows[i].PublishedAt,
			Category:       categoryRef(rows[i].CategorySlug, rows[i].CategoryName),
			Tags:           []app.TagView{},
		})
		ids = append(ids, rows[i].ID)
	}

	tags, err := r.tagsByPost(ctx, ids, query.Locale)
	if err != nil {
		return nil, 0, err
	}
	for i := range summaries {
		summaries[i].Tags = tags[summaries[i].ID]
	}

	return summaries, total, nil
}

func (r *Repository) GetPublishedBySlug(ctx context.Context, locale kernel.Locale, slug string) (app.PostDetail, error) {
	row, err := r.queries.GetPublishedPostBySlug(ctx, blogdb.GetPublishedPostBySlugParams{
		Locale: locale.String(),
		Slug:   slug,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return app.PostDetail{}, kernel.ErrNotFound
		}
		return app.PostDetail{}, fmt.Errorf("select published post: %w", err)
	}

	detail := app.PostDetail{
		PostSummary: app.PostSummary{
			ID:             row.ID,
			Slug:           row.Slug,
			Title:          row.Title,
			Excerpt:        row.Excerpt,
			IsFeatured:     row.IsFeatured,
			ReadingMinutes: int(row.ReadingMinutes),
			WordCount:      int(row.WordCount),
			PublishedAt:    row.PublishedAt,
			Category:       categoryRef(row.CategorySlug, row.CategoryName),
			Tags:           []app.TagView{},
		},
		ContentHTML:    row.ContentHtml,
		SEOTitle:       row.SeoTitle,
		SEODescription: row.SeoDescription,
		Related:        []app.RelatedPost{},
	}
	if row.AuthorName != nil {
		detail.AuthorName = *row.AuthorName
	}

	tags, err := r.tagsByPost(ctx, []uuid.UUID{row.ID}, locale)
	if err != nil {
		return app.PostDetail{}, err
	}
	detail.Tags = tags[row.ID]

	related, err := r.queries.ListRelatedPublishedPosts(ctx, blogdb.ListRelatedPublishedPostsParams{
		Locale: locale.String(),
		PostID: row.ID,
	})
	if err != nil {
		return app.PostDetail{}, fmt.Errorf("select related posts: %w", err)
	}
	for i := range related {
		detail.Related = append(detail.Related, app.RelatedPost{
			Slug:    related[i].Slug,
			Title:   related[i].Title,
			Excerpt: related[i].Excerpt,
		})
	}

	return detail, nil
}

func (r *Repository) tagsByPost(ctx context.Context, postIDs []uuid.UUID, locale kernel.Locale) (map[uuid.UUID][]app.TagView, error) {
	byPost := make(map[uuid.UUID][]app.TagView, len(postIDs))
	if len(postIDs) == 0 {
		return byPost, nil
	}

	rows, err := r.queries.ListTagsForPosts(ctx, blogdb.ListTagsForPostsParams{
		Locale:  locale.String(),
		PostIds: postIDs,
	})
	if err != nil {
		return nil, fmt.Errorf("select post tags: %w", err)
	}

	for i := range rows {
		name := rows[i].Slug
		if rows[i].Name != nil {
			name = *rows[i].Name
		}
		byPost[rows[i].PostID] = append(byPost[rows[i].PostID], app.TagView{
			ID:   rows[i].ID,
			Slug: rows[i].Slug,
			Name: name,
		})
	}

	for _, id := range postIDs {
		if _, found := byPost[id]; !found {
			byPost[id] = []app.TagView{}
		}
	}
	return byPost, nil
}

func (r *Repository) ByID(ctx context.Context, id uuid.UUID) (domain.Post, error) {
	row, err := r.queries.GetPostByID(ctx, id)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return domain.Post{}, kernel.ErrNotFound
		}
		return domain.Post{}, fmt.Errorf("select post: %w", err)
	}

	posts, err := r.hydrate(ctx, []blogdb.BlogPost{row})
	if err != nil {
		return domain.Post{}, err
	}
	return posts[0], nil
}

func (r *Repository) ListForAdmin(ctx context.Context, limit, offset int32) ([]domain.Post, int64, error) {
	rows, err := r.queries.ListPostsForAdmin(ctx, blogdb.ListPostsForAdminParams{
		PageLimit:  limit,
		PageOffset: offset,
	})
	if err != nil {
		return nil, 0, fmt.Errorf("select posts: %w", err)
	}

	total, err := r.queries.CountPosts(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("count posts: %w", err)
	}

	posts, err := r.hydrate(ctx, rows)
	if err != nil {
		return nil, 0, err
	}
	return posts, total, nil
}

func (r *Repository) hydrate(ctx context.Context, rows []blogdb.BlogPost) ([]domain.Post, error) {
	posts := make([]domain.Post, 0, len(rows))
	ids := make([]uuid.UUID, 0, len(rows))

	for i := range rows {
		posts = append(posts, domain.Post{
			ID:           rows[i].ID,
			CategoryID:   rows[i].CategoryID,
			CoverMediaID: rows[i].CoverMediaID,
			AuthorUserID: rows[i].AuthorUserID,
			IsFeatured:   rows[i].IsFeatured,
			TagIDs:       []uuid.UUID{},
			Translations: []domain.Translation{},
			CreatedAt:    rows[i].CreatedAt,
			UpdatedAt:    rows[i].UpdatedAt,
		})
		ids = append(ids, rows[i].ID)
	}

	if len(ids) == 0 {
		return posts, nil
	}

	byID := make(map[uuid.UUID]*domain.Post, len(posts))
	for i := range posts {
		byID[posts[i].ID] = &posts[i]
	}

	translations, err := r.queries.ListTranslationsForPosts(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("select post translations: %w", err)
	}
	for i := range translations {
		translation, err := toTranslation(translations[i])
		if err != nil {
			return nil, err
		}
		if target, found := byID[translations[i].PostID]; found {
			target.Translations = append(target.Translations, translation)
		}
	}

	tagRows, err := r.queries.ListTagsForPosts(ctx, blogdb.ListTagsForPostsParams{
		Locale:  kernel.LocaleEnglish.String(),
		PostIds: ids,
	})
	if err != nil {
		return nil, fmt.Errorf("select post tags: %w", err)
	}
	for i := range tagRows {
		if target, found := byID[tagRows[i].PostID]; found {
			target.TagIDs = append(target.TagIDs, tagRows[i].ID)
		}
	}

	return posts, nil
}

func (r *Repository) Save(ctx context.Context, post domain.Post, isNew bool, revisionBy *uuid.UUID) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin post transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	queries := r.queries.WithTx(tx)

	params := blogdb.CreatePostParams{
		ID:           post.ID,
		CategoryID:   post.CategoryID,
		CoverMediaID: post.CoverMediaID,
		AuthorUserID: post.AuthorUserID,
		IsFeatured:   post.IsFeatured,
	}

	if isNew {
		if _, err := queries.CreatePost(ctx, params); err != nil {
			return wrapUnique(err, "insert post")
		}
	} else {
		if _, err := queries.UpdatePost(ctx, blogdb.UpdatePostParams(params)); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return kernel.ErrNotFound
			}
			return wrapUnique(err, "update post")
		}
	}

	keepLocales := make([]string, 0, len(post.Translations))
	for i := range post.Translations {
		keepLocales = append(keepLocales, post.Translations[i].Locale.String())
	}

	if err := queries.DeletePostTranslationsExcept(ctx, blogdb.DeletePostTranslationsExceptParams{
		PostID:      post.ID,
		KeepLocales: keepLocales,
	}); err != nil {
		return fmt.Errorf("prune post translations: %w", err)
	}

	for i := range post.Translations {
		translation := &post.Translations[i]

		encoded, err := translation.Document.Encode()
		if err != nil {
			return err
		}

		stored, err := queries.UpsertPostTranslation(ctx, blogdb.UpsertPostTranslationParams{
			ID:             translation.ID,
			PostID:         post.ID,
			Locale:         translation.Locale.String(),
			Slug:           translation.Slug.String(),
			Title:          translation.Title,
			Excerpt:        translation.Excerpt,
			ContentJson:    encoded,
			ContentHtml:    translation.ContentHTML,
			ReadingMinutes: kernel.ToInt32(translation.ReadingMinutes),
			WordCount:      kernel.ToInt32(translation.WordCount),
			SeoTitle:       translation.SEOTitle,
			SeoDescription: translation.SEODescription,
			OgMediaID:      translation.OGMediaID,
			Status:         translation.Status.String(),
			ScheduledFor:   translation.ScheduledFor,
			PublishedAt:    translation.PublishedAt,
			SearchText: kernel.NormaliseForSearch(
				translation.Title,
				translation.Excerpt,
				translation.Slug.String(),
				translation.Document.PlainText(),
			),
		})
		if err != nil {
			return wrapUnique(err, "upsert post translation")
		}

		if err := queries.InsertPostRevision(ctx, blogdb.InsertPostRevisionParams{
			ID:            uuid.Must(uuid.NewV7()),
			TranslationID: stored.ID,
			Title:         translation.Title,
			ContentJson:   encoded,
			CreatedBy:     revisionBy,
		}); err != nil {
			return fmt.Errorf("record revision: %w", err)
		}
	}

	if err := queries.DeletePostTags(ctx, post.ID); err != nil {
		return fmt.Errorf("clear post tags: %w", err)
	}
	for _, tagID := range post.TagIDs {
		if err := queries.InsertPostTag(ctx, blogdb.InsertPostTagParams{
			PostID: post.ID,
			TagID:  tagID,
		}); err != nil {
			return fmt.Errorf("link post tag: %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit post transaction: %w", err)
	}
	return nil
}

func (r *Repository) Delete(ctx context.Context, id uuid.UUID) error {
	removed, err := r.queries.DeletePost(ctx, id)
	if err != nil {
		return fmt.Errorf("delete post: %w", err)
	}
	if removed == 0 {
		return kernel.ErrNotFound
	}
	return nil
}

func (r *Repository) SlugTakenByAnother(ctx context.Context, locale kernel.Locale, slug string, postID uuid.UUID) (bool, error) {
	taken, err := r.queries.PostSlugOwnedByAnother(ctx, blogdb.PostSlugOwnedByAnotherParams{
		Locale: locale.String(),
		Slug:   slug,
		PostID: postID,
	})
	if err != nil {
		return false, fmt.Errorf("check post slug: %w", err)
	}
	return taken, nil
}

func (r *Repository) CategoryExists(ctx context.Context, id uuid.UUID) (bool, error) {
	exists, err := r.queries.BlogCategoryExists(ctx, id)
	if err != nil {
		return false, fmt.Errorf("check blog category: %w", err)
	}
	return exists, nil
}

func (r *Repository) AllTagsExist(ctx context.Context, ids []uuid.UUID) (bool, error) {
	if len(ids) == 0 {
		return true, nil
	}
	found, err := r.queries.CountBlogTagsByIDs(ctx, ids)
	if err != nil {
		return false, fmt.Errorf("count blog tags: %w", err)
	}
	return found == int64(len(ids)), nil
}

func (r *Repository) PublishDue(ctx context.Context) (int, error) {
	rows, err := r.queries.PublishDuePosts(ctx)
	if err != nil {
		return 0, fmt.Errorf("publish due posts: %w", err)
	}
	return len(rows), nil
}

func toTranslation(row blogdb.ListTranslationsForPostsRow) (domain.Translation, error) {
	locale, err := kernel.ParseLocale(row.Locale)
	if err != nil {
		return domain.Translation{}, fmt.Errorf("post translation %s: %w", row.ID, err)
	}
	slug, err := kernel.NewSlug(row.Slug)
	if err != nil {
		return domain.Translation{}, fmt.Errorf("post translation %s: %w", row.ID, err)
	}
	status, err := domain.ParseStatus(row.Status)
	if err != nil {
		return domain.Translation{}, fmt.Errorf("post translation %s: %w", row.ID, err)
	}
	document, err := domain.ParseDocument(row.ContentJson)
	if err != nil {
		return domain.Translation{}, fmt.Errorf("post translation %s: %w", row.ID, err)
	}

	return domain.Translation{
		ID:             row.ID,
		Locale:         locale,
		Slug:           slug,
		Title:          row.Title,
		Excerpt:        row.Excerpt,
		Document:       document,
		ContentHTML:    row.ContentHtml,
		ReadingMinutes: int(row.ReadingMinutes),
		WordCount:      int(row.WordCount),
		SEOTitle:       row.SeoTitle,
		SEODescription: row.SeoDescription,
		OGMediaID:      row.OgMediaID,
		Status:         status,
		ScheduledFor:   row.ScheduledFor,
		PublishedAt:    row.PublishedAt,
	}, nil
}

func categoryRef(slug, name *string) *app.CategoryRef {
	if slug == nil {
		return nil
	}
	ref := app.CategoryRef{Slug: *slug}
	if name != nil {
		ref.Name = *name
	}
	return &ref
}

func optionalBool(value bool) pgtype.Bool {
	return pgtype.Bool{Bool: value, Valid: true}
}

func wrapUnique(err error, action string) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == uniqueViolation {
		return kernel.ErrAlreadyExists
	}
	return fmt.Errorf("%s: %w", action, err)
}
