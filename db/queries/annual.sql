-- name: CurrentITRRead :one
SELECT r.id, r.summary, d.original_name FROM portal_reads r
JOIN company_documents d ON d.id = r.document_id
WHERE r.company_id = $1 AND r.kind = 'itr' AND r.period = $2 AND d.removed_at IS NULL
ORDER BY r.read_at DESC, r.id DESC
LIMIT 1;
