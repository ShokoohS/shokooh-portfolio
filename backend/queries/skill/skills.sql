-- name: ListSkillCategoriesForLocale :many
SELECT
    c.id,
    c.slug,
    c.display_order,
    c.is_visible,
    t.name
FROM skill_categories c
JOIN skill_category_translations t ON t.category_id = c.id AND t.locale = sqlc.arg(locale)
WHERE (sqlc.narg(only_visible)::boolean IS NOT TRUE OR c.is_visible)
ORDER BY c.display_order, t.name;

-- name: ListSkillsForLocale :many
SELECT
    s.id,
    s.category_id,
    s.technology_id,
    s.proficiency_label,
    s.display_order,
    s.is_visible,
    t.name,
    t.description,
    tech.slug AS technology_slug,
    tech.usage_context AS technology_usage
FROM skills s
JOIN skill_translations t ON t.skill_id = s.id AND t.locale = sqlc.arg(locale)
LEFT JOIN technologies tech ON tech.id = s.technology_id
WHERE (sqlc.narg(only_visible)::boolean IS NOT TRUE OR s.is_visible)
ORDER BY s.category_id, s.display_order, t.name;

-- name: ListSkillCategoriesForAdmin :many
SELECT * FROM skill_categories ORDER BY display_order, slug;

-- name: GetSkillCategoryByID :one
SELECT * FROM skill_categories WHERE id = $1;

-- name: CreateSkillCategory :one
INSERT INTO skill_categories (id, slug, display_order, is_visible)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: UpdateSkillCategory :one
UPDATE skill_categories
SET slug = $2, display_order = $3, is_visible = $4
WHERE id = $1
RETURNING *;

-- name: DeleteSkillCategory :execrows
DELETE FROM skill_categories WHERE id = $1;

-- name: UpsertSkillCategoryTranslation :exec
INSERT INTO skill_category_translations (category_id, locale, name)
VALUES ($1, $2, $3)
ON CONFLICT (category_id, locale) DO UPDATE SET name = EXCLUDED.name;

-- name: DeleteSkillCategoryTranslationsExcept :exec
DELETE FROM skill_category_translations
WHERE category_id = sqlc.arg(category_id)
  AND locale <> ALL(sqlc.arg(keep_locales)::text[]);

-- name: ListSkillTranslationsForCategories :many
SELECT category_id, locale, name
FROM skill_category_translations
WHERE category_id = ANY(sqlc.arg(category_ids)::uuid[])
ORDER BY category_id, locale;

-- name: ListSkillsForAdmin :many
SELECT * FROM skills ORDER BY category_id, display_order;

-- name: GetSkillByID :one
SELECT * FROM skills WHERE id = $1;

-- name: ListTranslationsForSkills :many
SELECT skill_id, locale, name, description
FROM skill_translations
WHERE skill_id = ANY(sqlc.arg(skill_ids)::uuid[])
ORDER BY skill_id, locale;

-- name: CreateSkill :one
INSERT INTO skills (id, category_id, technology_id, proficiency_label, display_order, is_visible)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: UpdateSkill :one
UPDATE skills
SET category_id = $2,
    technology_id = $3,
    proficiency_label = $4,
    display_order = $5,
    is_visible = $6
WHERE id = $1
RETURNING *;

-- name: DeleteSkill :execrows
DELETE FROM skills WHERE id = $1;

-- name: UpsertSkillTranslation :exec
INSERT INTO skill_translations (skill_id, locale, name, description)
VALUES ($1, $2, $3, $4)
ON CONFLICT (skill_id, locale) DO UPDATE SET
    name = EXCLUDED.name,
    description = EXCLUDED.description;

-- name: DeleteSkillTranslationsExcept :exec
DELETE FROM skill_translations
WHERE skill_id = sqlc.arg(skill_id)
  AND locale <> ALL(sqlc.arg(keep_locales)::text[]);
