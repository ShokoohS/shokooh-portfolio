-- name: ListPublishedPosts :many
SELECT
    p.id,
    p.is_featured,
    t.id AS translation_id,
    t.slug,
    t.title,
    t.excerpt,
    t.reading_minutes,
    t.word_count,
    t.published_at,
    c.id AS category_id,
    ct.slug AS category_slug,
    ct.name AS category_name
FROM blog_post_translations t
JOIN blog_posts p ON p.id = t.post_id
LEFT JOIN blog_categories c ON c.id = p.category_id
LEFT JOIN blog_category_translations ct ON ct.category_id = c.id AND ct.locale = t.locale
WHERE t.locale = sqlc.arg(locale)
  AND t.status = 'published'
  AND (sqlc.narg(category_slug)::text IS NULL OR ct.slug = sqlc.narg(category_slug)::text)
  AND (
        sqlc.narg(tag_slug)::text IS NULL
        OR EXISTS (
            SELECT 1 FROM blog_post_tags link
            JOIN blog_tags tag ON tag.id = link.tag_id
            WHERE link.post_id = p.id AND tag.slug = sqlc.narg(tag_slug)::text
        )
      )
ORDER BY p.is_featured DESC, t.published_at DESC
LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset);

-- name: CountPublishedPosts :one
SELECT count(*)
FROM blog_post_translations t
JOIN blog_posts p ON p.id = t.post_id
LEFT JOIN blog_categories c ON c.id = p.category_id
LEFT JOIN blog_category_translations ct ON ct.category_id = c.id AND ct.locale = t.locale
WHERE t.locale = sqlc.arg(locale)
  AND t.status = 'published'
  AND (sqlc.narg(category_slug)::text IS NULL OR ct.slug = sqlc.narg(category_slug)::text)
  AND (
        sqlc.narg(tag_slug)::text IS NULL
        OR EXISTS (
            SELECT 1 FROM blog_post_tags link
            JOIN blog_tags tag ON tag.id = link.tag_id
            WHERE link.post_id = p.id AND tag.slug = sqlc.narg(tag_slug)::text
        )
      );

-- name: GetPublishedPostBySlug :one
SELECT
    p.id,
    p.is_featured,
    t.id AS translation_id,
    t.slug,
    t.title,
    t.excerpt,
    t.content_html,
    t.reading_minutes,
    t.word_count,
    t.seo_title,
    t.seo_description,
    t.published_at,
    ct.slug AS category_slug,
    ct.name AS category_name,
    u.display_name AS author_name
FROM blog_post_translations t
JOIN blog_posts p ON p.id = t.post_id
LEFT JOIN blog_categories c ON c.id = p.category_id
LEFT JOIN blog_category_translations ct ON ct.category_id = c.id AND ct.locale = t.locale
LEFT JOIN admin_users u ON u.id = p.author_user_id
WHERE t.locale = sqlc.arg(locale)
  AND t.slug = sqlc.arg(slug)
  AND t.status = 'published';

-- name: ListTagsForPosts :many
SELECT link.post_id, tag.id, tag.slug, tt.name
FROM blog_post_tags link
JOIN blog_tags tag ON tag.id = link.tag_id
LEFT JOIN blog_tag_translations tt ON tt.tag_id = tag.id AND tt.locale = sqlc.arg(locale)
WHERE link.post_id = ANY(sqlc.arg(post_ids)::uuid[])
ORDER BY link.post_id, tag.slug;

-- name: ListRelatedPublishedPosts :many
SELECT DISTINCT
    related.id,
    rt.slug,
    rt.title,
    rt.excerpt
FROM blog_post_tags link
JOIN blog_post_tags other ON other.tag_id = link.tag_id AND other.post_id <> link.post_id
JOIN blog_posts related ON related.id = other.post_id
JOIN blog_post_translations rt
     ON rt.post_id = related.id AND rt.locale = sqlc.arg(locale) AND rt.status = 'published'
WHERE link.post_id = sqlc.arg(post_id)
LIMIT 5;

-- name: ListBlogCategories :many
SELECT c.id, c.display_order, c.is_visible, t.locale, t.slug, t.name, t.description
FROM blog_categories c
LEFT JOIN blog_category_translations t ON t.category_id = c.id
WHERE (sqlc.narg(locale)::text IS NULL OR t.locale = sqlc.narg(locale)::text)
  AND (sqlc.narg(only_visible)::boolean IS NOT TRUE OR c.is_visible)
ORDER BY c.display_order, t.name;

-- name: CreateBlogCategory :one
INSERT INTO blog_categories (id, display_order, is_visible) VALUES ($1, $2, $3) RETURNING *;

-- name: UpdateBlogCategory :one
UPDATE blog_categories SET display_order = $2, is_visible = $3 WHERE id = $1 RETURNING *;

-- name: DeleteBlogCategory :execrows
DELETE FROM blog_categories WHERE id = $1;

-- name: BlogCategoryExists :one
SELECT EXISTS (SELECT 1 FROM blog_categories WHERE id = $1);

-- name: UpsertBlogCategoryTranslation :exec
INSERT INTO blog_category_translations (category_id, locale, slug, name, description)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (category_id, locale) DO UPDATE SET
    slug = EXCLUDED.slug, name = EXCLUDED.name, description = EXCLUDED.description;

-- name: DeleteBlogCategoryTranslationsExcept :exec
DELETE FROM blog_category_translations
WHERE category_id = sqlc.arg(category_id)
  AND locale <> ALL(sqlc.arg(keep_locales)::text[]);

-- name: ListBlogTags :many
SELECT tag.id, tag.slug, t.locale, t.name
FROM blog_tags tag
LEFT JOIN blog_tag_translations t ON t.tag_id = tag.id
ORDER BY tag.slug, t.locale;

-- name: CreateBlogTag :one
INSERT INTO blog_tags (id, slug) VALUES ($1, $2) RETURNING *;

-- name: DeleteBlogTag :execrows
DELETE FROM blog_tags WHERE id = $1;

-- name: UpsertBlogTagTranslation :exec
INSERT INTO blog_tag_translations (tag_id, locale, name)
VALUES ($1, $2, $3)
ON CONFLICT (tag_id, locale) DO UPDATE SET name = EXCLUDED.name;

-- name: CountBlogTagsByIDs :one
SELECT count(*) FROM blog_tags WHERE id = ANY(sqlc.arg(tag_ids)::uuid[]);

-- name: ListPostsForAdmin :many
SELECT * FROM blog_posts
ORDER BY created_at DESC
LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset);

-- name: CountPosts :one
SELECT count(*) FROM blog_posts;

-- name: GetPostByID :one
SELECT * FROM blog_posts WHERE id = $1;

-- name: ListTranslationsForPosts :many
SELECT
    id, post_id, locale, slug, title, excerpt, content_json, content_html,
    reading_minutes, word_count, seo_title, seo_description, og_media_id,
    status, scheduled_for, published_at
FROM blog_post_translations
WHERE post_id = ANY(sqlc.arg(post_ids)::uuid[])
ORDER BY post_id, locale;

-- name: CreatePost :one
INSERT INTO blog_posts (id, category_id, cover_media_id, author_user_id, is_featured)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: UpdatePost :one
UPDATE blog_posts
SET category_id = $2, cover_media_id = $3, author_user_id = $4, is_featured = $5
WHERE id = $1
RETURNING *;

-- name: DeletePost :execrows
DELETE FROM blog_posts WHERE id = $1;

-- name: UpsertPostTranslation :one
INSERT INTO blog_post_translations (
    id, post_id, locale, slug, title, excerpt, content_json, content_html,
    reading_minutes, word_count, seo_title, seo_description, og_media_id,
    status, scheduled_for, published_at, search_text
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17)
ON CONFLICT (post_id, locale) DO UPDATE SET
    slug = EXCLUDED.slug,
    title = EXCLUDED.title,
    excerpt = EXCLUDED.excerpt,
    content_json = EXCLUDED.content_json,
    content_html = EXCLUDED.content_html,
    reading_minutes = EXCLUDED.reading_minutes,
    word_count = EXCLUDED.word_count,
    seo_title = EXCLUDED.seo_title,
    seo_description = EXCLUDED.seo_description,
    og_media_id = EXCLUDED.og_media_id,
    status = EXCLUDED.status,
    scheduled_for = EXCLUDED.scheduled_for,
    published_at = EXCLUDED.published_at,
    search_text = EXCLUDED.search_text
RETURNING *;

-- name: DeletePostTranslationsExcept :exec
DELETE FROM blog_post_translations
WHERE post_id = sqlc.arg(post_id)
  AND locale <> ALL(sqlc.arg(keep_locales)::text[]);

-- name: DeletePostTags :exec
DELETE FROM blog_post_tags WHERE post_id = $1;

-- name: InsertPostTag :exec
INSERT INTO blog_post_tags (post_id, tag_id) VALUES ($1, $2);

-- name: InsertPostRevision :exec
INSERT INTO blog_post_revisions (id, translation_id, title, content_json, created_by)
VALUES ($1, $2, $3, $4, $5);

-- name: ListPostRevisions :many
SELECT id, translation_id, title, created_by, created_at
FROM blog_post_revisions
WHERE translation_id = ANY(sqlc.arg(translation_ids)::uuid[])
ORDER BY created_at DESC
LIMIT 50;

-- name: PostSlugOwnedByAnother :one
SELECT EXISTS (
    SELECT 1 FROM blog_post_translations
    WHERE locale = sqlc.arg(locale)
      AND slug = sqlc.arg(slug)
      AND post_id <> sqlc.arg(post_id)
);

-- name: PublishDuePosts :many
UPDATE blog_post_translations
SET status = 'published', published_at = coalesce(published_at, now())
WHERE status = 'scheduled' AND scheduled_for <= now()
RETURNING id, post_id, locale, slug;
