-- name: ListDocumentRequirements :many
SELECT code, name, grouping, condition, not_in_tally, ca_checked FROM document_requirements ORDER BY position;

-- name: CompanySoftware :one
SELECT accounting_software FROM companies WHERE id = $1;
