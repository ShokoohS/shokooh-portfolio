-- name: GetAdminUserByEmail :one
SELECT * FROM admin_users WHERE email = $1;

-- name: GetAdminUserByID :one
SELECT * FROM admin_users WHERE id = $1;

-- name: CreateAdminUser :one
INSERT INTO admin_users (id, email, password_hash, display_name, role)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: UpdateAdminUserPassword :exec
UPDATE admin_users SET password_hash = $2 WHERE id = $1;

-- name: RecordAdminUserLogin :exec
UPDATE admin_users SET last_login_at = now() WHERE id = $1;

-- name: CountAdminUsers :one
SELECT count(*) FROM admin_users;
