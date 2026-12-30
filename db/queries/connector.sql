-- name: CreateConnectorToken :one
INSERT INTO connector_tokens (firm_id, name, token_hash) VALUES ($1, $2, $3) RETURNING id;

-- name: ConnectorByToken :one
-- The firm of a token that has not been revoked; it is marked as seen.
UPDATE connector_tokens SET last_seen_at = now()
WHERE token_hash = $1 AND revoked_at IS NULL
RETURNING id, firm_id;

-- name: FirmByName :one
SELECT id FROM firms WHERE name = $1;
