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
