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

-- name: CompanyGSTRates :many
SELECT master_guid, applicable_from, igst_bp FROM tally_gst_rates WHERE company_id = $1
ORDER BY master_guid, applicable_from;

-- name: CreateReconRun :one
INSERT INTO recon_runs (firm_id, company_id, gstin, period, sync_id, filed_return_id, ran_by, pair, portal_read,
    prepared_form, closed)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
RETURNING id, ran_at;

-- name: CreateFinding :exec
INSERT INTO findings (firm_id, run_id, kind, field, match_key, books_paise, filed_paise,
                      books_source, filed_source, message, state, affects)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12);

-- name: LatestRun :one
SELECT r.id, r.pair, r.gstin, r.period, r.ran_at, r.closed, u.name AS ran_by_name
FROM recon_runs r
JOIN companies c ON c.id = r.company_id
JOIN users u ON u.id = r.ran_by
WHERE r.company_id = $1 AND c.firm_id = $2
ORDER BY r.ran_at DESC, r.id DESC
LIMIT 1;

-- name: LatestRunOfPair :one
SELECT r.id, r.pair, r.gstin, r.period, r.ran_at, r.closed, u.name AS ran_by_name
FROM recon_runs r
JOIN companies c ON c.id = r.company_id
JOIN users u ON u.id = r.ran_by
WHERE r.company_id = $1 AND c.firm_id = $2 AND r.pair = $3 AND r.gstin = $4 AND r.period = $5
ORDER BY r.ran_at DESC, r.id DESC
LIMIT 1;

-- name: RecentRuns :many
-- The latest run of each pair, GSTIN and month, newest first.
SELECT * FROM (
    SELECT DISTINCT ON (r.pair, r.gstin, r.period) r.id, r.pair, r.gstin, r.period, r.ran_at, u.name AS ran_by_name,
           (SELECT count(*) FROM findings f WHERE f.run_id = r.id AND f.kind <> 'note')::int AS differences
    FROM recon_runs r JOIN users u ON u.id = r.ran_by
    WHERE r.company_id = $1 AND r.firm_id = $2
    ORDER BY r.pair, r.gstin, r.period, r.ran_at DESC, r.id DESC
) x ORDER BY ran_at DESC;

-- name: PairFindingKeys :many
-- Every finding (not note) of the earlier runs of a pair, GSTIN and month, newest run first.
SELECT f.run_id, f.kind, f.field, f.match_key, f.message
FROM findings f JOIN recon_runs r ON r.id = f.run_id
WHERE r.company_id = $1 AND r.pair = $2 AND r.gstin = $3 AND r.period = $4 AND f.kind <> 'note'
ORDER BY r.ran_at DESC, r.id DESC;

-- name: FormDependents :many
SELECT form, reason FROM form_dependencies WHERE depends_on = $1 ORDER BY form;

-- name: CurrentPortalRead :one
-- The newest read of a kind from a current file, for a GSTIN and month.
SELECT r.id FROM portal_reads r
JOIN company_documents d ON d.id = r.document_id
WHERE r.company_id = $1 AND r.kind = $2 AND r.gstin = $3 AND r.period = $4 AND d.removed_at IS NULL
ORDER BY r.read_at DESC, r.id DESC
LIMIT 1;

-- name: GSTR3BFiledValues :many
SELECT tbl, row_key, col, place, label, paise FROM gstr3b_values WHERE read_id = $1;

-- name: GSTR2BDocuments :many
SELECT part, section, supplier_gstin, supplier_name, doc_type, number, doc_date, original_number, itc_available, itc_reason,
       taxable_paise, igst_paise, cgst_paise, sgst_paise, cess_paise
FROM gstr2b_documents WHERE read_id = $1 ORDER BY id;

-- name: CurrentPreparedForm :one
SELECT id FROM prepared_forms
WHERE company_id = $1 AND form = $2 AND gstin = $3 AND period = $4
ORDER BY prepared_at DESC, id DESC
LIMIT 1;

-- name: Similarities :many
-- pg_trgm similarity of every pair of the two lists, in whole percent.
SELECT a.i::int AS a, b.j::int AS b, (similarity(a.t, b.t) * 100)::int AS percent
FROM unnest(@left_texts::text[]) WITH ORDINALITY AS a(t, i)
CROSS JOIN unnest(@right_texts::text[]) WITH ORDINALITY AS b(t, j);

-- name: RunFindings :many
SELECT id, kind, field, match_key, books_paise, filed_paise, books_source, filed_source, message, state, affects
FROM findings
WHERE run_id = $1
ORDER BY id;

-- name: CurrentGSTR3BReads :many
-- The company's current filed-GSTR-3B reads of a month, newest first (gstin '' when the layout was
-- not recognised: the check says which GSTIN).
SELECT r.id, r.gstin FROM portal_reads r
JOIN company_documents d ON d.id = r.document_id
WHERE r.company_id = $1 AND r.kind = 'gstr3b' AND r.period = $2 AND d.removed_at IS NULL
ORDER BY r.read_at DESC, r.id DESC;
