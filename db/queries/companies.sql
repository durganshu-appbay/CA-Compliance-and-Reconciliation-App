-- name: CreateCompany :one
INSERT INTO companies (firm_id, legal_name, pan) VALUES ($1, $2, $3) RETURNING *;

-- name: AddCompanyGSTIN :exec
INSERT INTO company_gstins (firm_id, company_id, gstin) VALUES ($1, $2, $3);

-- name: ListCompanies :many
SELECT c.id, c.firm_id, c.legal_name, c.pan,
       coalesce(array_agg(g.gstin ORDER BY g.gstin) FILTER (WHERE g.gstin IS NOT NULL), '{}')::text[] AS gstins
FROM companies c
LEFT JOIN company_gstins g ON g.company_id = c.id
WHERE c.firm_id = $1
GROUP BY c.id
ORDER BY c.legal_name;

-- name: GetCompany :one
SELECT c.id, c.firm_id, c.legal_name, c.pan,
       coalesce(array_agg(g.gstin ORDER BY g.gstin) FILTER (WHERE g.gstin IS NOT NULL), '{}')::text[] AS gstins
FROM companies c
LEFT JOIN company_gstins g ON g.company_id = c.id
WHERE c.firm_id = $1 AND c.id = $2
GROUP BY c.id;
