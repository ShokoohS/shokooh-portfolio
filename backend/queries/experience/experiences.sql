-- name: ListExperiencesForLocale :many
SELECT
    e.id,
    e.company_name,
    e.company_url,
    e.location,
    e.started_on,
    e.ended_on,
    e.display_order,
    e.is_visible,
    t.job_title,
    t.company_description,
    t.summary
FROM experiences e
JOIN experience_translations t ON t.experience_id = e.id AND t.locale = sqlc.arg(locale)
WHERE (sqlc.narg(only_visible)::boolean IS NOT TRUE OR e.is_visible)
ORDER BY e.started_on DESC, e.display_order;

-- name: ListHighlightsForExperiences :many
SELECT experience_id, id, kind, body, display_order
FROM experience_highlights
WHERE experience_id = ANY(sqlc.arg(experience_ids)::uuid[])
  AND locale = sqlc.arg(locale)
ORDER BY experience_id, kind, display_order;

-- name: ListTechnologiesForExperiences :many
SELECT
    link.experience_id,
    t.id,
    t.slug,
    t.name,
    t.icon_key,
    t.usage_context
FROM experience_technologies link
JOIN technologies t ON t.id = link.technology_id
WHERE link.experience_id = ANY(sqlc.arg(experience_ids)::uuid[])
ORDER BY link.experience_id, link.display_order, t.name;

-- name: ListExperiencesForAdmin :many
SELECT * FROM experiences
ORDER BY started_on DESC, display_order;

-- name: GetExperienceByID :one
SELECT * FROM experiences WHERE id = $1;

-- name: ListTranslationsForExperiences :many
SELECT experience_id, locale, job_title, company_description, summary
FROM experience_translations
WHERE experience_id = ANY(sqlc.arg(experience_ids)::uuid[])
ORDER BY experience_id, locale;

-- name: ListAllHighlightsForExperiences :many
SELECT experience_id, id, locale, kind, body, display_order
FROM experience_highlights
WHERE experience_id = ANY(sqlc.arg(experience_ids)::uuid[])
ORDER BY experience_id, locale, kind, display_order;

-- name: CreateExperience :one
INSERT INTO experiences (
    id, company_name, company_url, location, started_on, ended_on, display_order, is_visible
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING *;

-- name: UpdateExperience :one
UPDATE experiences
SET company_name = $2,
    company_url = $3,
    location = $4,
    started_on = $5,
    ended_on = $6,
    display_order = $7,
    is_visible = $8
WHERE id = $1
RETURNING *;

-- name: DeleteExperience :execrows
DELETE FROM experiences WHERE id = $1;

-- name: UpsertExperienceTranslation :exec
INSERT INTO experience_translations (
    experience_id, locale, job_title, company_description, summary
) VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (experience_id, locale) DO UPDATE SET
    job_title = EXCLUDED.job_title,
    company_description = EXCLUDED.company_description,
    summary = EXCLUDED.summary;

-- name: DeleteExperienceTranslationsExcept :exec
DELETE FROM experience_translations
WHERE experience_id = sqlc.arg(experience_id)
  AND locale <> ALL(sqlc.arg(keep_locales)::text[]);

-- name: DeleteHighlightsForExperience :exec
DELETE FROM experience_highlights WHERE experience_id = $1;

-- name: InsertExperienceHighlight :exec
INSERT INTO experience_highlights (id, experience_id, locale, kind, body, display_order)
VALUES ($1, $2, $3, $4, $5, $6);

-- name: DeleteExperienceTechnologies :exec
DELETE FROM experience_technologies WHERE experience_id = $1;

-- name: InsertExperienceTechnology :exec
INSERT INTO experience_technologies (experience_id, technology_id, display_order)
VALUES ($1, $2, $3);
