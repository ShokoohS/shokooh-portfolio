-- name: ListTechnologies :many
SELECT * FROM technologies
WHERE (sqlc.narg(usage_context)::text IS NULL OR usage_context = sqlc.narg(usage_context)::text)
  AND (sqlc.narg(only_visible)::boolean IS NOT TRUE OR is_visible)
ORDER BY usage_context, display_order, name;

-- name: GetTechnologyByID :one
SELECT * FROM technologies WHERE id = $1;

-- name: CreateTechnology :one
INSERT INTO technologies (id, slug, name, icon_key, usage_context, display_order, is_visible)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: UpdateTechnology :one
UPDATE technologies
SET slug = $2, name = $3, icon_key = $4, usage_context = $5, display_order = $6, is_visible = $7
WHERE id = $1
RETURNING *;

-- name: DeleteTechnology :execrows
DELETE FROM technologies WHERE id = $1;

-- name: CountTechnologiesByIDs :one
SELECT count(*) FROM technologies WHERE id = ANY(sqlc.arg(technology_ids)::uuid[]);
