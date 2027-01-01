-- name: ListPublishedProjects :many
SELECT
    p.id,
    p.is_featured,
    p.display_order,
    p.repository_url,
    p.live_demo_url,
    p.started_on,
    p.ended_on,
    pt.id AS translation_id,
    pt.slug,
    pt.title,
    pt.summary,
    pt.published_at,
    c.slug AS category_slug,
    ct.name AS category_name
FROM project_translations pt
JOIN projects p ON p.id = pt.project_id
LEFT JOIN project_categories c ON c.id = p.category_id
LEFT JOIN project_category_translations ct
       ON ct.category_id = c.id AND ct.locale = pt.locale
WHERE pt.locale = sqlc.arg(locale)
  AND pt.status = 'published'
  AND (sqlc.narg(category_slug)::text IS NULL OR c.slug = sqlc.narg(category_slug)::text)
  AND (sqlc.narg(featured)::boolean IS NULL OR p.is_featured = sqlc.narg(featured)::boolean)
  AND (
        sqlc.narg(technology_slug)::text IS NULL
        OR EXISTS (
            SELECT 1
            FROM project_technologies link
            JOIN technologies tech ON tech.id = link.technology_id
            WHERE link.project_id = p.id
              AND tech.slug = sqlc.narg(technology_slug)::text
        )
      )
ORDER BY p.is_featured DESC, p.display_order, pt.published_at DESC, pt.title
LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset);

-- name: CountPublishedProjects :one
SELECT count(*)
FROM project_translations pt
JOIN projects p ON p.id = pt.project_id
LEFT JOIN project_categories c ON c.id = p.category_id
WHERE pt.locale = sqlc.arg(locale)
  AND pt.status = 'published'
  AND (sqlc.narg(category_slug)::text IS NULL OR c.slug = sqlc.narg(category_slug)::text)
  AND (sqlc.narg(featured)::boolean IS NULL OR p.is_featured = sqlc.narg(featured)::boolean)
  AND (
        sqlc.narg(technology_slug)::text IS NULL
        OR EXISTS (
            SELECT 1
            FROM project_technologies link
            JOIN technologies tech ON tech.id = link.technology_id
            WHERE link.project_id = p.id
              AND tech.slug = sqlc.narg(technology_slug)::text
        )
      );

-- name: GetPublishedProjectBySlug :one
SELECT
    p.id,
    p.is_featured,
    p.display_order,
    p.repository_url,
    p.live_demo_url,
    p.started_on,
    p.ended_on,
    pt.id AS translation_id,
    pt.slug,
    pt.title,
    pt.summary,
    pt.seo_title,
    pt.seo_description,
    pt.published_at,
    c.slug AS category_slug,
    ct.name AS category_name
FROM project_translations pt
JOIN projects p ON p.id = pt.project_id
LEFT JOIN project_categories c ON c.id = p.category_id
LEFT JOIN project_category_translations ct
       ON ct.category_id = c.id AND ct.locale = pt.locale
WHERE pt.locale = sqlc.arg(locale)
  AND pt.slug = sqlc.arg(slug)
  AND pt.status = 'published';

-- name: ListSectionsForTranslations :many
SELECT translation_id, id, kind, display_order, body
FROM project_case_study_sections
WHERE translation_id = ANY(sqlc.arg(translation_ids)::uuid[])
ORDER BY translation_id, display_order, kind;

-- name: ListTechnologiesForProjects :many
SELECT
    link.project_id,
    t.id,
    t.slug,
    t.name,
    t.icon_key,
    t.usage_context
FROM project_technologies link
JOIN technologies t ON t.id = link.technology_id
WHERE link.project_id = ANY(sqlc.arg(project_ids)::uuid[])
ORDER BY link.project_id, link.display_order, t.name;

-- name: ListRelatedPublishedProjects :many
SELECT
    related.id,
    rt.slug,
    rt.title,
    rt.summary
FROM project_related_projects rel
JOIN projects related ON related.id = rel.related_project_id
JOIN project_translations rt
     ON rt.project_id = related.id AND rt.locale = sqlc.arg(locale) AND rt.status = 'published'
WHERE rel.project_id = sqlc.arg(project_id)
ORDER BY rel.display_order, rt.title;

-- name: ListProjectsForAdmin :many
SELECT
    p.id,
    p.category_id,
    p.is_featured,
    p.display_order,
    p.repository_url,
    p.live_demo_url,
    p.started_on,
    p.ended_on,
    p.created_at,
    p.updated_at
FROM projects p
ORDER BY p.display_order, p.created_at DESC
LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset);

-- name: CountProjects :one
SELECT count(*) FROM projects;

-- name: GetProjectByID :one
SELECT * FROM projects WHERE id = $1;

-- name: ListTranslationsForProjects :many
SELECT
    id,
    project_id,
    locale,
    slug,
    title,
    summary,
    seo_title,
    seo_description,
    status,
    published_at
FROM project_translations
WHERE project_id = ANY(sqlc.arg(project_ids)::uuid[])
ORDER BY project_id, locale;

-- name: CreateProject :one
INSERT INTO projects (
    id, category_id, is_featured, display_order,
    repository_url, live_demo_url, started_on, ended_on
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING *;

-- name: UpdateProject :one
UPDATE projects
SET category_id = $2,
    is_featured = $3,
    display_order = $4,
    repository_url = $5,
    live_demo_url = $6,
    started_on = $7,
    ended_on = $8
WHERE id = $1
RETURNING *;

-- name: DeleteProject :execrows
DELETE FROM projects WHERE id = $1;

-- name: UpsertProjectTranslation :one
INSERT INTO project_translations (
    id, project_id, locale, slug, title, summary,
    seo_title, seo_description, status, published_at, search_text
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
ON CONFLICT (project_id, locale) DO UPDATE SET
    slug = EXCLUDED.slug,
    title = EXCLUDED.title,
    summary = EXCLUDED.summary,
    seo_title = EXCLUDED.seo_title,
    seo_description = EXCLUDED.seo_description,
    status = EXCLUDED.status,
    published_at = EXCLUDED.published_at,
    search_text = EXCLUDED.search_text
RETURNING *;

-- name: DeleteProjectTranslationsExcept :exec
DELETE FROM project_translations
WHERE project_id = sqlc.arg(project_id)
  AND locale <> ALL(sqlc.arg(keep_locales)::text[]);

-- name: DeleteSectionsForTranslation :exec
DELETE FROM project_case_study_sections WHERE translation_id = $1;

-- name: InsertSection :exec
INSERT INTO project_case_study_sections (id, translation_id, kind, display_order, body)
VALUES ($1, $2, $3, $4, $5);

-- name: DeleteProjectTechnologies :exec
DELETE FROM project_technologies WHERE project_id = $1;

-- name: InsertProjectTechnology :exec
INSERT INTO project_technologies (project_id, technology_id, display_order)
VALUES ($1, $2, $3);

-- name: DeleteRelatedProjects :exec
DELETE FROM project_related_projects WHERE project_id = $1;

-- name: InsertRelatedProject :exec
INSERT INTO project_related_projects (project_id, related_project_id, display_order)
VALUES ($1, $2, $3);

-- name: SlugOwnedByAnotherProject :one
SELECT EXISTS (
    SELECT 1 FROM project_translations
    WHERE locale = sqlc.arg(locale)
      AND slug = sqlc.arg(slug)
      AND project_id <> sqlc.arg(project_id)
);
