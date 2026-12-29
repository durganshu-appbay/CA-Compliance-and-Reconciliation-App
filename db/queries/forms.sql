-- name: VoucherLinesInPeriod :many
-- Every line of the vouchers that count in the books in a period, with each ledger's category
-- (a person's choice, else the most specific rule) and the party ledger's GST registration type.
SELECT v.id AS voucher_id, v.guid AS voucher_guid, v.base_type, v.voucher_type, v.voucher_number, v.voucher_date, v.reference, v.reference_date,
       v.party_name, v.party_gstin, v.place_of_supply,
       coalesce((SELECT p.gst_reg_type FROM tally_ledgers p
                 WHERE p.company_id = v.company_id AND p.name = v.party_name AND p.deleted_at IS NULL LIMIT 1), '')::text AS party_reg_type,
       l.position, l.ledger_name, l.amount_paise, coalesce(tl.guid, '')::text AS ledger_guid,
       coalesce(c.category, (SELECT r.category FROM ledger_category_rules r
                             WHERE r.primary_group = tl.primary_group
                               AND (r.tax_type IS NULL OR r.tax_type = tl.tax_type)
                               AND (r.gst_duty_head IS NULL OR r.gst_duty_head = tl.gst_duty_head)
                             ORDER BY (r.tax_type IS NOT NULL)::int + (r.gst_duty_head IS NOT NULL)::int DESC
                             LIMIT 1), '')::text AS category
FROM book_vouchers v
JOIN book_lines l ON l.voucher_id = v.id
LEFT JOIN tally_ledgers tl ON tl.company_id = v.company_id AND tl.name = l.ledger_name AND tl.deleted_at IS NULL
LEFT JOIN ledger_category_choices c ON c.company_id = v.company_id AND c.ledger_guid = tl.guid
WHERE v.company_id = $1 AND v.deleted_at IS NULL AND NOT v.cancelled AND NOT v.optional
  AND v.voucher_date BETWEEN @period_start::date AND @period_end::date
ORDER BY v.voucher_date, v.voucher_number, v.id, l.position;

-- name: VoucherItemsInPeriod :many
-- The stock items on those vouchers, with the ledger each is booked to.
SELECT i.voucher_id, i.ledger_name, coalesce(s.guid, '')::text AS item_guid
FROM book_items i
JOIN book_vouchers v ON v.id = i.voucher_id
LEFT JOIN tally_stock_items s ON s.company_id = v.company_id AND s.name = i.item_name AND s.deleted_at IS NULL
WHERE v.company_id = $1 AND v.deleted_at IS NULL AND NOT v.cancelled AND NOT v.optional
  AND v.voucher_date BETWEEN @period_start::date AND @period_end::date;

-- name: ThresholdValues :many
SELECT value, effective_from, effective_to FROM thresholds WHERE key = $1 AND value IS NOT NULL
ORDER BY effective_from NULLS FIRST;

-- name: CurrentGSTR2BRead :one
-- The GSTR-2B read from the newest current file for a GSTIN and month.
SELECT r.id FROM portal_reads r
JOIN company_documents d ON d.id = r.document_id
WHERE r.company_id = $1 AND r.kind = 'gstr2b' AND r.gstin = $2 AND r.period = $3 AND d.removed_at IS NULL
ORDER BY r.read_at DESC, r.id DESC
LIMIT 1;

-- name: GSTR2BSummary :many
SELECT part, grp, section, igst_paise, cgst_paise, sgst_paise, cess_paise FROM gstr2b_summary WHERE read_id = $1;

-- name: CreatePreparedForm :one
INSERT INTO prepared_forms (firm_id, company_id, form, gstin, period, sync_id, gstr2b_read, output, notes, prepared_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
RETURNING id, prepared_at;

-- name: InsertPreparedFields :copyfrom
INSERT INTO prepared_form_fields (form_id, position, key, section, label, paise, formula, inputs, sources)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: PreparedFormsOfCompany :many
-- The current preparation of each form, GSTIN and period.
SELECT DISTINCT ON (f.form, f.gstin, f.period) f.id, f.form, f.gstin, f.period, f.status, f.prepared_at,
       u.name AS prepared_by_name,
       (SELECT count(*) FROM prepared_form_fields x WHERE x.form_id = f.id AND x.paise IS NULL)::int AS blanks
FROM prepared_forms f JOIN users u ON u.id = f.prepared_by
WHERE f.company_id = $1 AND f.firm_id = $2
ORDER BY f.form, f.gstin, f.period DESC, f.prepared_at DESC, f.id DESC;

-- name: GetPreparedForm :one
SELECT f.id, f.company_id, f.form, f.gstin, f.period, f.sync_id, f.gstr2b_read, f.status, f.output, f.notes,
       f.prepared_at, u.name AS prepared_by_name
FROM prepared_forms f JOIN users u ON u.id = f.prepared_by
WHERE f.id = $1 AND f.company_id = $2 AND f.firm_id = $3;

-- name: PreparedFields :many
SELECT f.key, f.section, f.label, f.paise, f.formula, f.inputs, f.sources, f.entered_at,
       coalesce(u.name, '')::text AS entered_by_name
FROM prepared_form_fields f LEFT JOIN users u ON u.id = f.entered_by
WHERE f.form_id = $1
ORDER BY f.position;

-- name: SetPreparedField :execrows
UPDATE prepared_form_fields SET paise = $3, entered_by = $4, entered_at = now()
WHERE form_id = $1 AND key = $2;

-- name: SetDerivedField :exec
UPDATE prepared_form_fields SET paise = $3 WHERE form_id = $1 AND key = $2;

-- name: SetPreparedFormStatus :execrows
UPDATE prepared_forms SET status = $2 WHERE id = $1 AND status = 'draft';
