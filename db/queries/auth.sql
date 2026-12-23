-- name: GetFirmByName :one
SELECT * FROM firms WHERE name = $1;

-- name: CreateFirm :one
INSERT INTO firms (name) VALUES ($1) RETURNING *;

-- name: CreateUser :one
INSERT INTO users (firm_id, email, name, role, password_hash)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: GetUserByEmail :one
SELECT * FROM users WHERE lower(email) = lower(@email::text);

-- name: CreateSession :exec
INSERT INTO sessions (token_hash, user_id, expires_at) VALUES ($1, $2, $3);

-- name: GetSessionUser :one
SELECT u.*
FROM sessions s
JOIN users u ON u.id = s.user_id
WHERE s.token_hash = $1 AND s.expires_at > now() AND u.active;

-- name: DeleteSession :one
DELETE FROM sessions WHERE token_hash = $1 RETURNING user_id;

-- name: InsertAuditEntry :exec
INSERT INTO audit_log (firm_id, user_id, entity, entity_id, action, old_value, new_value)
VALUES ($1, $2, $3, $4, $5, $6, $7);
