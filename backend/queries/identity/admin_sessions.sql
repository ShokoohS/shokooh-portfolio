-- name: CreateSession :one
INSERT INTO admin_sessions (
    id, user_id, token_hash, ip_hash, user_agent, idle_expires_at, absolute_expires_at
) VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: GetActiveSessionByTokenHash :one
SELECT
    sqlc.embed(s),
    u.email,
    u.display_name,
    u.role,
    u.is_active
FROM admin_sessions s
JOIN admin_users u ON u.id = s.user_id
WHERE s.token_hash = $1
  AND s.revoked_at IS NULL
  AND s.idle_expires_at > now()
  AND s.absolute_expires_at > now();

-- name: TouchSession :exec
UPDATE admin_sessions
SET last_seen_at = now(),
    idle_expires_at = LEAST(sqlc.arg(idle_expires_at)::timestamptz, absolute_expires_at)
WHERE id = sqlc.arg(id) AND revoked_at IS NULL;

-- name: RevokeSession :exec
UPDATE admin_sessions SET revoked_at = now()
WHERE token_hash = $1 AND revoked_at IS NULL;

-- name: RevokeAllSessionsForUser :exec
UPDATE admin_sessions SET revoked_at = now()
WHERE user_id = $1 AND revoked_at IS NULL;

-- name: ListActiveSessionsForUser :many
SELECT * FROM admin_sessions
WHERE user_id = $1
  AND revoked_at IS NULL
  AND idle_expires_at > now()
  AND absolute_expires_at > now()
ORDER BY last_seen_at DESC;

-- name: DeleteExpiredSessions :execrows
DELETE FROM admin_sessions
WHERE absolute_expires_at < now() - interval '30 days';
