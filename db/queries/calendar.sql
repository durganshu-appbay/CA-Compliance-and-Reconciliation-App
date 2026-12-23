-- name: ListDueDateRules :many
SELECT id, form_code, kind, params, gst_frequency, description, effective_from, effective_to, ca_checked
FROM due_date_rules ORDER BY id;

-- name: ListDueDateExtensions :many
SELECT form_code, period_start, new_due_date, notification FROM due_date_extensions;

-- name: ListCompanyFilings :many
SELECT form_code, scope, period_start, ack_no, filed_on FROM company_filings WHERE company_id = $1;

-- name: CreateCompanyFiling :one
INSERT INTO company_filings (firm_id, company_id, form_code, scope, period_start, ack_no, filed_on, recorded_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING id;

-- name: CompanyOnboardedOn :one
SELECT onboarded_on FROM companies WHERE id = $1;

-- name: FormExists :one
SELECT EXISTS (SELECT 1 FROM forms WHERE code = $1);
