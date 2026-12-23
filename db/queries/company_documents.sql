-- name: DocumentGrouping :one
SELECT grouping FROM document_requirements WHERE code = $1;

-- name: CreateCompanyDocument :one
INSERT INTO company_documents (firm_id, company_id, document_code, period, original_name, storage_key,
    file_type, size, sha256, uploaded_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
RETURNING id, uploaded_at;

-- name: ListCurrentCompanyDocuments :many
SELECT d.id, d.document_code, d.period, d.original_name, d.file_type, d.size, d.uploaded_at, u.name AS uploaded_by_name
FROM company_documents d JOIN users u ON u.id = d.uploaded_by
WHERE d.company_id = $1 AND d.removed_at IS NULL
ORDER BY d.document_code, d.period, d.uploaded_at, d.id;

-- name: GetCompanyDocument :one
-- A document of one of the firm's companies; removed ones are found too, so callers check.
SELECT id, company_id, document_code, period, original_name, storage_key, file_type, size, sha256, removed_at
FROM company_documents
WHERE id = $1 AND company_id = $2 AND firm_id = $3;

-- name: RemoveCompanyDocument :execrows
UPDATE company_documents SET removed_by = $2, removed_at = now()
WHERE id = $1 AND removed_at IS NULL;

-- name: ListAllCompanyDocuments :many
-- Every record, removed or not, oldest first: the history (used by tests).
SELECT id, document_code, period, original_name, storage_key, sha256, removed_at
FROM company_documents WHERE company_id = $1 ORDER BY id;
