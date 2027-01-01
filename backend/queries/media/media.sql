-- name: CreateMediaAsset :one
INSERT INTO media_assets (
    id, bucket, storage_key, original_filename, mime_type, size_bytes,
    width, height, checksum_sha256, kind, uploaded_by
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
RETURNING *;

-- name: GetMediaAssetByID :one
SELECT * FROM media_assets WHERE id = $1;

-- name: FindMediaAssetByChecksum :one
SELECT * FROM media_assets WHERE checksum_sha256 = $1 LIMIT 1;

-- name: ListMediaAssets :many
SELECT * FROM media_assets
WHERE (sqlc.narg(kind)::text IS NULL OR kind = sqlc.narg(kind)::text)
ORDER BY created_at DESC
LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset);

-- name: CountMediaAssets :one
SELECT count(*) FROM media_assets
WHERE (sqlc.narg(kind)::text IS NULL OR kind = sqlc.narg(kind)::text);

-- name: DeleteMediaAsset :execrows
DELETE FROM media_assets WHERE id = $1;

-- name: ListTranslationsForMediaAssets :many
SELECT media_asset_id, locale, alt_text, caption
FROM media_asset_translations
WHERE media_asset_id = ANY(sqlc.arg(media_asset_ids)::uuid[])
ORDER BY media_asset_id, locale;

-- name: UpsertMediaAssetTranslation :exec
INSERT INTO media_asset_translations (media_asset_id, locale, alt_text, caption)
VALUES ($1, $2, $3, $4)
ON CONFLICT (media_asset_id, locale) DO UPDATE SET
    alt_text = EXCLUDED.alt_text,
    caption = EXCLUDED.caption;

-- name: DeleteMediaAssetTranslationsExcept :exec
DELETE FROM media_asset_translations
WHERE media_asset_id = sqlc.arg(media_asset_id)
  AND locale <> ALL(sqlc.arg(keep_locales)::text[]);

-- name: NextResumeVersion :one
SELECT coalesce(max(version), 0) + 1 FROM resume_files WHERE locale = $1;

-- name: ClearCurrentResume :exec
UPDATE resume_files SET is_current = false WHERE locale = $1 AND is_current;

-- name: InsertResumeFile :one
INSERT INTO resume_files (id, media_asset_id, locale, version, is_current)
VALUES ($1, $2, $3, $4, true)
RETURNING *;

-- name: GetCurrentResume :one
SELECT
    r.id,
    r.locale,
    r.version,
    r.created_at,
    sqlc.embed(m)
FROM resume_files r
JOIN media_assets m ON m.id = r.media_asset_id
WHERE r.locale = $1 AND r.is_current;

-- name: ListResumeFiles :many
SELECT
    r.id,
    r.locale,
    r.version,
    r.is_current,
    r.created_at,
    sqlc.embed(m)
FROM resume_files r
JOIN media_assets m ON m.id = r.media_asset_id
ORDER BY r.locale, r.version DESC;
