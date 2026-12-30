-- name: TDSLedgerSections :many
SELECT ledger_guid, section_code FROM tds_ledger_sections WHERE company_id = $1;

-- name: SetTDSLedgerSection :exec
INSERT INTO tds_ledger_sections (company_id, firm_id, ledger_guid, section_code, chosen_by)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (company_id, ledger_guid) DO UPDATE
SET section_code = EXCLUDED.section_code, chosen_by = EXCLUDED.chosen_by, chosen_at = now();

-- name: TDSSections :many
SELECT code, section, nature FROM tds_sections ORDER BY code;

-- name: TDSChallans :many
SELECT voucher_guid, bsr_code, challan_serial, interest_paise, fee_paise, others_paise FROM tds_challans WHERE company_id = $1;

-- name: UpsertTDSChallan :exec
INSERT INTO tds_challans (company_id, firm_id, voucher_guid, bsr_code, challan_serial, interest_paise, fee_paise, others_paise, entered_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
ON CONFLICT (company_id, voucher_guid) DO UPDATE
SET bsr_code = EXCLUDED.bsr_code, challan_serial = EXCLUDED.challan_serial, interest_paise = EXCLUDED.interest_paise,
    fee_paise = EXCLUDED.fee_paise, others_paise = EXCLUDED.others_paise, entered_by = EXCLUDED.entered_by, entered_at = now();

-- name: GetTDSDeductor :one
SELECT deductor_type, address1, address2, address3, address4, address5, state_code, pincode, email, phone,
       resp_name, resp_designation, resp_pan, resp_address1, resp_state_code, resp_pincode, resp_email, resp_phone
FROM tds_deductor_details WHERE company_id = $1;

-- name: UpsertTDSDeductor :exec
INSERT INTO tds_deductor_details (company_id, firm_id, deductor_type, address1, address2, address3, address4, address5,
    state_code, pincode, email, phone, resp_name, resp_designation, resp_pan, resp_address1, resp_state_code, resp_pincode,
    resp_email, resp_phone, updated_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21)
ON CONFLICT (company_id) DO UPDATE SET deductor_type = EXCLUDED.deductor_type, address1 = EXCLUDED.address1,
    address2 = EXCLUDED.address2, address3 = EXCLUDED.address3, address4 = EXCLUDED.address4, address5 = EXCLUDED.address5,
    state_code = EXCLUDED.state_code, pincode = EXCLUDED.pincode, email = EXCLUDED.email, phone = EXCLUDED.phone,
    resp_name = EXCLUDED.resp_name, resp_designation = EXCLUDED.resp_designation, resp_pan = EXCLUDED.resp_pan,
    resp_address1 = EXCLUDED.resp_address1, resp_state_code = EXCLUDED.resp_state_code, resp_pincode = EXCLUDED.resp_pincode,
    resp_email = EXCLUDED.resp_email, resp_phone = EXCLUDED.resp_phone, updated_by = EXCLUDED.updated_by, updated_at = now();

-- name: TDSStateCodes :many
SELECT code, name, coalesce(gst_code, '')::text AS gst_code FROM tds_state_codes ORDER BY code;

-- name: CompanyForTDS :one
SELECT c.legal_name, c.pan, c.tan, c.registered_address, coalesce(c.registered_state, '')::text AS registered_state,
       c.email, c.phone,
       coalesce((SELECT a.value #>> '{}' FROM company_answers a WHERE a.company_id = c.id AND a.question_key = 'entity_type'), '')::text AS entity_type
FROM companies c WHERE c.id = $1 AND c.firm_id = $2;

-- name: LedgerPANs :many
SELECT name, pan FROM tally_ledgers WHERE company_id = $1 AND deleted_at IS NULL;

-- name: VoucherGUIDs :many
SELECT id, guid FROM book_vouchers WHERE company_id = $1 AND id = ANY(@ids::bigint[]);

-- name: CurrentForm168Read :one
SELECT r.id FROM portal_reads r
JOIN company_documents d ON d.id = r.document_id
WHERE r.company_id = $1 AND r.kind = 'form26as' AND r.period = $2 AND d.removed_at IS NULL
ORDER BY r.read_at DESC, r.id DESC
LIMIT 1;

-- name: TDSEntriesOfRead :many
SELECT part, deductor_name, tan, section, transaction_date, booking_status, amount_paise, tax_paise, deposited_paise
FROM tds_entries WHERE read_id = $1 ORDER BY id;

-- name: CompanyGSTINs :many
SELECT gstin FROM company_gstins WHERE company_id = $1 ORDER BY gstin;

-- name: CurrentCSIFile :one
-- The quarter's current challan file (.csi); period is the quarter's first month.
SELECT d.id, d.original_name, d.uploaded_at, u.name AS uploaded_by_name
FROM company_documents d JOIN users u ON u.id = d.uploaded_by
WHERE d.company_id = $1 AND d.firm_id = $2 AND d.document_code = 'TDS_CSI' AND d.period = $3 AND d.removed_at IS NULL
ORDER BY d.id DESC LIMIT 1;
