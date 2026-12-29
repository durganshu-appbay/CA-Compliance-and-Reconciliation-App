-- name: CompanyHasGSTIN :one
SELECT EXISTS (
    SELECT 1 FROM company_gstins g
    JOIN companies c ON c.id = g.company_id
    WHERE g.company_id = $1 AND c.firm_id = $2 AND g.gstin = $3
);

-- name: LatestFiledReturn :one
-- The newest filed GSTR-1 whose uploaded file is still current (rows from before 4b have no file).
SELECT f.id, f.raw FROM filed_returns f
LEFT JOIN company_documents d ON d.id = f.document_id
WHERE f.company_id = $1 AND f.gstin = $2 AND f.form = 'GSTR-1' AND f.period = $3
  AND (f.document_id IS NULL OR d.removed_at IS NULL)
ORDER BY f.uploaded_at DESC, f.id DESC
LIMIT 1;

-- name: LatestSyncOfYear :one
-- The last successful sync of a financial year, after a full sync of it.
SELECT s.id FROM tally_syncs s
WHERE s.company_id = $1 AND s.fy = $2 AND s.status = 'ok'
  AND EXISTS (SELECT 1 FROM tally_syncs f WHERE f.company_id = s.company_id AND f.fy = s.fy AND f.kind = 'full' AND f.status = 'ok')
ORDER BY s.finished_at DESC, s.id DESC
LIMIT 1;

-- name: SalesLinesInPeriod :many
-- Lines of the sales vouchers that count in the books, with each ledger's category: a
-- person's choice, else the most specific rule.
SELECT v.id AS voucher_id, v.voucher_number, v.voucher_date, v.party_name, v.party_gstin, v.place_of_supply,
       l.ledger_name, l.amount_paise, coalesce(tl.guid, '')::text AS ledger_guid,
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
WHERE v.company_id = $1 AND v.base_type = 'Sales' AND v.deleted_at IS NULL AND NOT v.cancelled AND NOT v.optional
  AND v.voucher_date BETWEEN @period_start::date AND @period_end::date
ORDER BY v.voucher_date, v.voucher_number, v.id, l.position;

-- name: SalesItemsInPeriod :many
-- The stock items on those vouchers, with the ledger each is booked to.
SELECT i.voucher_id, i.ledger_name, coalesce(s.guid, '')::text AS item_guid
FROM book_items i
JOIN book_vouchers v ON v.id = i.voucher_id
LEFT JOIN tally_stock_items s ON s.company_id = v.company_id AND s.name = i.item_name AND s.deleted_at IS NULL
WHERE v.company_id = $1 AND v.base_type = 'Sales' AND v.deleted_at IS NULL AND NOT v.cancelled AND NOT v.optional
  AND v.voucher_date BETWEEN @period_start::date AND @period_end::date;

-- name: CompanyGSTRates :many
SELECT master_guid, applicable_from, igst_bp FROM tally_gst_rates WHERE company_id = $1
ORDER BY master_guid, applicable_from;

-- name: CreateReconRun :one
INSERT INTO recon_runs (firm_id, company_id, gstin, period, sync_id, filed_return_id, ran_by)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING id, ran_at;

-- name: CreateFinding :exec
INSERT INTO findings (firm_id, run_id, kind, field, match_key, books_paise, filed_paise,
                      books_source, filed_source, message)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10);

-- name: LatestRun :one
SELECT r.id, r.gstin, r.period, r.ran_at, u.name AS ran_by_name
FROM recon_runs r
JOIN companies c ON c.id = r.company_id
JOIN users u ON u.id = r.ran_by
WHERE r.company_id = $1 AND c.firm_id = $2
ORDER BY r.ran_at DESC, r.id DESC
LIMIT 1;

-- name: RunFindings :many
SELECT id, kind, field, match_key, books_paise, filed_paise, books_source, filed_source, message
FROM findings
WHERE run_id = $1
ORDER BY id;
