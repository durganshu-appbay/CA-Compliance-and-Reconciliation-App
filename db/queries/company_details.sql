-- name: GetCompanyDetails :one
SELECT * FROM companies WHERE id = $1 AND firm_id = $2;

-- name: UpdateCompanyDetails :one
UPDATE companies SET
    legal_name = $3, trade_name = $4, cin = $5, incorporation_date = $6, tan = $7,
    registered_address = $8, registered_state = $9, email = $10, phone = $11,
    accounting_software = $12, books_up_to = $13, auditor_name = $14, auditor_firm_reg_no = $15,
    auditor_email = $16, trainee_id = $17, manager_id = $18, version = version + 1
WHERE id = $1 AND firm_id = $2 AND version = @expected_version
RETURNING version;

-- name: ListCompanyGSTINs :many
SELECT gstin, registration_type, filing_frequency FROM company_gstins
WHERE company_id = $1 ORDER BY gstin;

-- name: AddCompanyGSTINDetails :exec
INSERT INTO company_gstins (firm_id, company_id, gstin, registration_type, filing_frequency)
VALUES ($1, $2, $3, $4, $5);

-- name: UpdateCompanyGSTIN :exec
UPDATE company_gstins SET registration_type = $3, filing_frequency = $4
WHERE company_id = $1 AND gstin = $2;

-- name: ListCompanyRegistrations :many
SELECT kind, number, coalesce(state_code, '')::text AS state_code FROM company_registrations
WHERE company_id = $1 ORDER BY id;

-- name: DeleteCompanyRegistrations :exec
DELETE FROM company_registrations WHERE company_id = $1;

-- name: AddCompanyRegistration :exec
INSERT INTO company_registrations (firm_id, company_id, kind, number, state_code)
VALUES ($1, $2, $3, $4, sqlc.narg(state_code));

-- name: ListCompanyDirectors :many
SELECT name, din, pan, designation, email, mobile FROM company_directors
WHERE company_id = $1 ORDER BY position;

-- name: DeleteCompanyDirectors :exec
DELETE FROM company_directors WHERE company_id = $1;

-- name: AddCompanyDirector :exec
INSERT INTO company_directors (firm_id, company_id, position, name, din, pan, designation, email, mobile)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: ListCompanySignatories :many
SELECT name, authorised, has_dsc, dsc_expiry FROM company_signatories
WHERE company_id = $1 ORDER BY position;

-- name: DeleteCompanySignatories :exec
DELETE FROM company_signatories WHERE company_id = $1;

-- name: AddCompanySignatory :exec
INSERT INTO company_signatories (firm_id, company_id, position, name, authorised, has_dsc, dsc_expiry)
VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: FirmUserIDs :many
SELECT id FROM users WHERE firm_id = $1 AND active;

-- name: ListFirmUsers :many
SELECT id, name, role FROM users WHERE firm_id = $1 AND active ORDER BY name;

-- name: ListGSTStates :many
SELECT code, name FROM gst_states ORDER BY name;
