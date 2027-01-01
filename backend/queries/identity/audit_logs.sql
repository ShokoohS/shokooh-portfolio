-- name: AppendAuditLog :exec
INSERT INTO audit_logs (
    id, actor_user_id, actor_email, action, entity_type, entity_id, metadata, ip_hash
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: ListAuditLogs :many
SELECT * FROM audit_logs
ORDER BY created_at DESC
LIMIT $1 OFFSET $2;

-- name: CountAuditLogs :one
SELECT count(*) FROM audit_logs;
