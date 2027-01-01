-- name: CreateContactMessage :one
INSERT INTO contact_messages (
    id, name, email, subject, body, locale, status, ip_hash, user_agent, referer,
    notification_status, notification_next_attempt_at
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
RETURNING *;

-- name: ListContactMessages :many
SELECT * FROM contact_messages
WHERE (sqlc.narg(status)::text IS NULL OR status = sqlc.narg(status)::text)
  AND (sqlc.narg(search)::text IS NULL
       OR name ILIKE '%' || sqlc.narg(search)::text || '%'
       OR email::text ILIKE '%' || sqlc.narg(search)::text || '%'
       OR subject ILIKE '%' || sqlc.narg(search)::text || '%'
       OR body ILIKE '%' || sqlc.narg(search)::text || '%')
ORDER BY created_at DESC
LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset);

-- name: CountContactMessages :one
SELECT count(*) FROM contact_messages
WHERE (sqlc.narg(status)::text IS NULL OR status = sqlc.narg(status)::text)
  AND (sqlc.narg(search)::text IS NULL
       OR name ILIKE '%' || sqlc.narg(search)::text || '%'
       OR email::text ILIKE '%' || sqlc.narg(search)::text || '%'
       OR subject ILIKE '%' || sqlc.narg(search)::text || '%'
       OR body ILIKE '%' || sqlc.narg(search)::text || '%');

-- name: CountUnreadContactMessages :one
SELECT count(*) FROM contact_messages WHERE status = 'unread';

-- name: GetContactMessage :one
SELECT * FROM contact_messages WHERE id = $1;

-- name: SetContactMessageStatus :one
UPDATE contact_messages
SET status = sqlc.arg(status),
    read_at = CASE WHEN sqlc.arg(status)::text IN ('read', 'archived') THEN coalesce(read_at, now()) ELSE read_at END,
    archived_at = CASE WHEN sqlc.arg(status)::text = 'archived' THEN now() ELSE NULL END
WHERE id = sqlc.arg(id)
RETURNING *;

-- name: ClaimPendingNotifications :many
UPDATE contact_messages
SET notification_attempts = notification_attempts + 1
WHERE id IN (
    SELECT id FROM contact_messages
    WHERE notification_status = 'pending'
      AND (notification_next_attempt_at IS NULL OR notification_next_attempt_at <= now())
    ORDER BY created_at
    LIMIT sqlc.arg(batch_size)
    FOR UPDATE SKIP LOCKED
)
RETURNING *;

-- name: MarkNotificationSent :exec
UPDATE contact_messages
SET notification_status = 'sent', notification_last_error = NULL, notification_next_attempt_at = NULL
WHERE id = $1;

-- name: MarkNotificationFailed :exec
UPDATE contact_messages
SET notification_status = sqlc.arg(status),
    notification_last_error = sqlc.arg(last_error),
    notification_next_attempt_at = sqlc.narg(next_attempt_at)
WHERE id = sqlc.arg(id);
