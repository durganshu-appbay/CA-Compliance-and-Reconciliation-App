-- name: CreatePortalRead :one
INSERT INTO portal_reads (firm_id, company_id, document_id, kind, gstin, pan, period, summary, read_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING id;

-- name: InsertGSTR2BDocuments :copyfrom
INSERT INTO gstr2b_documents (firm_id, read_id, part, section, supplier_gstin, supplier_name, supplier_filed,
    supplier_period, doc_type, supply_type, number, doc_date, original_type, original_number, original_date,
    place_of_supply, reverse_charge, itc_available, itc_reason, port_code, value_paise, taxable_paise,
    igst_paise, cgst_paise, sgst_paise, cess_paise)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22,
    $23, $24, $25, $26);

-- name: InsertGSTR2BSummary :copyfrom
INSERT INTO gstr2b_summary (firm_id, read_id, part, grp, section, igst_paise, cgst_paise, sgst_paise, cess_paise)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: InsertGSTR3BValues :copyfrom
INSERT INTO gstr3b_values (firm_id, read_id, tbl, row_key, col, place, label, paise)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: InsertTDSEntries :copyfrom
INSERT INTO tds_entries (firm_id, read_id, part, deductor_name, tan, section, transaction_date, booking_status,
    booking_date, remarks, amount_paise, tax_paise, deposited_paise)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13);

-- name: CompanyPAN :one
SELECT pan FROM companies WHERE id = $1 AND firm_id = $2;

-- name: CreateFiledReturnFromDocument :one
INSERT INTO filed_returns (firm_id, company_id, gstin, form, period, file_sha256, raw, uploaded_by, document_id)
VALUES ($1, $2, $3, 'GSTR-1', $4, $5, $6, $7, $8)
RETURNING id;

-- name: CurrentPortalReads :many
-- What was read from the company's current files, newest period first.
SELECT r.id, r.document_id, r.kind, r.gstin, r.pan, r.period, r.summary, r.read_at,
       d.document_code, d.original_name, u.name AS read_by_name
FROM portal_reads r
JOIN company_documents d ON d.id = r.document_id
JOIN users u ON u.id = r.read_by
WHERE r.company_id = $1 AND r.firm_id = $2 AND d.removed_at IS NULL
ORDER BY r.period DESC, r.kind, r.read_at DESC, r.id DESC;

-- name: GSTR3BReadOfCompany :one
-- A current filed-GSTR-3B read of the company, for checking its figures.
SELECT r.id, r.gstin, r.period FROM portal_reads r
JOIN company_documents d ON d.id = r.document_id
WHERE r.id = $1 AND r.company_id = $2 AND r.firm_id = $3 AND r.kind = 'gstr3b' AND d.removed_at IS NULL;

-- name: CreateGSTR3BCheck :one
INSERT INTO gstr3b_checks (firm_id, read_id, gstin, checked_by) VALUES ($1, $2, $3, $4) RETURNING id;

-- name: InsertGSTR3BCheckedValues :copyfrom
INSERT INTO gstr3b_checked_values (check_id, tbl, row_key, col, place, label, paise, origin)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: LatestGSTR3BCheck :one
SELECT c.id, c.gstin, c.checked_at, u.name AS checked_by_name
FROM gstr3b_checks c JOIN users u ON u.id = c.checked_by
WHERE c.read_id = $1
ORDER BY c.id DESC LIMIT 1;

-- name: GSTR3BCheckedValues :many
SELECT tbl, row_key, col, place, label, paise, origin FROM gstr3b_checked_values WHERE check_id = $1;
