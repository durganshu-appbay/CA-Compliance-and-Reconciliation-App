-- name: CompanyHasGSTIN :one
SELECT EXISTS (
    SELECT 1 FROM company_gstins g
    JOIN companies c ON c.id = g.company_id
    WHERE g.company_id = $1 AND c.firm_id = $2 AND g.gstin = $3
);

-- name: CreateFiledReturn :one
INSERT INTO filed_returns (firm_id, company_id, gstin, form, period, file_sha256, raw, uploaded_by)
VALUES ($1, $2, $3, 'GSTR-1', $4, $5, $6, $7)
RETURNING id;

-- name: LatestFiledReturn :one
SELECT id, raw FROM filed_returns
WHERE company_id = $1 AND gstin = $2 AND form = 'GSTR-1' AND period = $3
ORDER BY uploaded_at DESC, id DESC
LIMIT 1;

-- name: LatestPullCovering :one
SELECT id FROM tally_pulls
WHERE company_id = $1 AND from_date <= @period_start::date AND to_date >= @period_end::date
ORDER BY pulled_at DESC, id DESC
LIMIT 1;

-- name: VoucherLinesInPeriod :many
SELECT v.id AS voucher_id, v.voucher_number, v.voucher_date, v.party_gstin, v.place_of_supply,
       l.kind, l.rate_bp, l.amount_paise
FROM vouchers v
JOIN voucher_lines l ON l.voucher_id = v.id
WHERE v.pull_id = $1 AND v.voucher_date BETWEEN @period_start::date AND @period_end::date
ORDER BY v.voucher_date, v.voucher_number, v.id, l.id;

-- name: CreateReconRun :one
INSERT INTO recon_runs (firm_id, company_id, gstin, period, pull_id, filed_return_id, ran_by)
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
