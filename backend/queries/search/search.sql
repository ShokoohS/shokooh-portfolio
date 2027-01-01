-- name: SearchProjects :many
SELECT
    pt.slug,
    pt.title,
    pt.summary,
    ts_rank(pt.search_vector, websearch_to_tsquery('simple', sqlc.arg(query))) AS rank,
    similarity(pt.search_text, sqlc.arg(query)) AS closeness
FROM project_translations pt
WHERE pt.locale = sqlc.arg(locale)
  AND pt.status = 'published'
  AND (pt.search_vector @@ websearch_to_tsquery('simple', sqlc.arg(query))
       OR pt.search_text ILIKE '%' || sqlc.arg(query) || '%')
ORDER BY rank DESC, closeness DESC, pt.published_at DESC
LIMIT sqlc.arg(result_limit);

-- name: SearchPosts :many
SELECT
    bt.slug,
    bt.title,
    bt.excerpt,
    bt.reading_minutes,
    ts_rank(bt.search_vector, websearch_to_tsquery('simple', sqlc.arg(query))) AS rank,
    similarity(bt.search_text, sqlc.arg(query)) AS closeness
FROM blog_post_translations bt
WHERE bt.locale = sqlc.arg(locale)
  AND bt.status = 'published'
  AND (bt.search_vector @@ websearch_to_tsquery('simple', sqlc.arg(query))
       OR bt.search_text ILIKE '%' || sqlc.arg(query) || '%')
ORDER BY rank DESC, closeness DESC, bt.published_at DESC
LIMIT sqlc.arg(result_limit);
