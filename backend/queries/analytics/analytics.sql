-- name: RecordPageView :exec
INSERT INTO page_views (
    path, locale, entity_type, entity_slug, visitor_hash,
    referrer_host, referrer_category, device_class
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: SummariseRange :one
SELECT
    count(*) AS views,
    count(DISTINCT visitor_hash) AS visitors
FROM page_views
WHERE occurred_at >= sqlc.arg(from_time)
  AND occurred_at < sqlc.arg(to_time)
  AND device_class <> 'bot';

-- name: TopPaths :many
SELECT path, locale, count(*) AS views, count(DISTINCT visitor_hash) AS visitors
FROM page_views
WHERE occurred_at >= sqlc.arg(from_time)
  AND occurred_at < sqlc.arg(to_time)
  AND device_class <> 'bot'
GROUP BY path, locale
ORDER BY views DESC
LIMIT sqlc.arg(result_limit);

-- name: ViewsByDay :many
SELECT
    date_trunc('day', occurred_at)::date AS day,
    count(*) AS views,
    count(DISTINCT visitor_hash) AS visitors
FROM page_views
WHERE occurred_at >= sqlc.arg(from_time)
  AND occurred_at < sqlc.arg(to_time)
  AND device_class <> 'bot'
GROUP BY day
ORDER BY day;

-- name: ReferrerBreakdown :many
SELECT referrer_category, count(*) AS views
FROM page_views
WHERE occurred_at >= sqlc.arg(from_time)
  AND occurred_at < sqlc.arg(to_time)
  AND device_class <> 'bot'
GROUP BY referrer_category
ORDER BY views DESC;

-- name: RollUpDay :exec
INSERT INTO analytics_daily (day, path, locale, views, unique_visitors)
SELECT
    date_trunc('day', occurred_at)::date,
    path,
    locale,
    count(*),
    count(DISTINCT visitor_hash)
FROM page_views
WHERE occurred_at >= sqlc.arg(from_time)
  AND occurred_at < sqlc.arg(to_time)
  AND device_class <> 'bot'
GROUP BY 1, 2, 3
ON CONFLICT (day, path, locale) DO UPDATE SET
    views = EXCLUDED.views,
    unique_visitors = EXCLUDED.unique_visitors;

-- name: DeleteOldPageViews :execrows
DELETE FROM page_views WHERE occurred_at < sqlc.arg(cutoff);
