-- name: ListProjectCategories :many
SELECT
    c.id,
    c.slug,
    c.display_order,
    c.is_visible,
    t.locale,
    t.name,
    t.description
FROM project_categories c
LEFT JOIN project_category_translations t ON t.category_id = c.id
WHERE (sqlc.narg(locale)::text IS NULL OR t.locale = sqlc.narg(locale)::text)
  AND (sqlc.narg(only_visible)::boolean IS NOT TRUE OR c.is_visible)
ORDER BY c.display_order, c.slug, t.locale;

-- name: GetProjectCategoryByID :one
SELECT * FROM project_categories WHERE id = $1;

-- name: CreateProjectCategory :one
INSERT INTO project_categories (id, slug, display_order, is_visible)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: UpdateProjectCategory :one
UPDATE project_categories
SET slug = $2, display_order = $3, is_visible = $4
WHERE id = $1
RETURNING *;

-- name: DeleteProjectCategory :execrows
DELETE FROM project_categories WHERE id = $1;

-- name: UpsertProjectCategoryTranslation :exec
INSERT INTO project_category_translations (category_id, locale, name, description)
VALUES ($1, $2, $3, $4)
ON CONFLICT (category_id, locale)
DO UPDATE SET name = EXCLUDED.name, description = EXCLUDED.description;

-- name: DeleteProjectCategoryTranslationsExcept :exec
DELETE FROM project_category_translations
WHERE category_id = sqlc.arg(category_id)
  AND locale <> ALL(sqlc.arg(keep_locales)::text[]);
