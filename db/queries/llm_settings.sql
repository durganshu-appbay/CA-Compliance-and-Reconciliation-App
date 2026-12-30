-- name: GetLLMSettings :one
SELECT s.provider, s.url, s.model, s.enabled, s.key_sealed, s.key_last4, s.updated_at, u.name AS updated_by_name
FROM llm_settings s JOIN users u ON u.id = s.updated_by
WHERE s.firm_id = $1;

-- name: SaveLLMSettings :exec
INSERT INTO llm_settings (firm_id, provider, url, model, enabled, key_sealed, key_last4, updated_by, updated_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, now())
ON CONFLICT (firm_id) DO UPDATE SET provider = EXCLUDED.provider, url = EXCLUDED.url, model = EXCLUDED.model,
    enabled = EXCLUDED.enabled, key_sealed = EXCLUDED.key_sealed, key_last4 = EXCLUDED.key_last4,
    updated_by = EXCLUDED.updated_by, updated_at = now();
