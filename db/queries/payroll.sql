-- name: InsertSalaryRows :copyfrom
INSERT INTO salary_rows (firm_id, read_id, position, employee_code, name, uan, esic_ip, gross_paise, epf_wages_paise,
    days_paid, ncp_days, eps_member, last_working_day, esic_reason)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14);

-- name: CurrentSalaryRegister :one
SELECT r.id, d.original_name FROM portal_reads r
JOIN company_documents d ON d.id = r.document_id
WHERE r.company_id = $1 AND r.kind = 'salary_register' AND r.period = $2 AND d.removed_at IS NULL
ORDER BY r.read_at DESC, r.id DESC
LIMIT 1;

-- name: SalaryRows :many
SELECT employee_code, name, uan, esic_ip, gross_paise, epf_wages_paise, days_paid, ncp_days, eps_member,
       last_working_day, esic_reason
FROM salary_rows WHERE read_id = $1 ORDER BY position;

-- name: CompanyAnswer :one
SELECT value FROM company_answers WHERE company_id = $1 AND question_key = $2;

-- name: CurrentCompanyDocument :one
-- The newest current file of a document that has no period.
SELECT d.id, d.original_name, d.uploaded_at FROM company_documents d
WHERE d.company_id = $1 AND d.firm_id = $2 AND d.document_code = $3 AND d.removed_at IS NULL
ORDER BY d.id DESC LIMIT 1;

-- name: LatestESICMapping :one
SELECT m.fields, m.confirmed_at, u.name AS confirmed_by_name
FROM esic_template_mappings m JOIN users u ON u.id = m.confirmed_by
WHERE m.company_id = $1 AND m.fingerprint = $2
ORDER BY m.id DESC LIMIT 1;

-- name: SaveESICMapping :exec
INSERT INTO esic_template_mappings (firm_id, company_id, fingerprint, headers, fields, confirmed_by)
VALUES ($1, $2, $3, $4, $5, $6);

-- name: AddSubmissionResult :one
INSERT INTO portal_submission_results (firm_id, company_id, kind, period, result, note, recorded_by)
VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id;

-- name: SubmissionResults :many
-- What the portals said about the company's files, newest first.
SELECT s.id, s.kind, s.period, s.result, s.note, s.recorded_at, u.name AS recorded_by_name
FROM portal_submission_results s JOIN users u ON u.id = s.recorded_by
WHERE s.company_id = $1 AND s.firm_id = $2
ORDER BY s.id DESC LIMIT 200;
