-- name: ComplianceItems :many
SELECT id, grp, description, unit, affects FROM compliance_items ORDER BY position, id;

-- name: ComplianceItem :one
SELECT id, grp, description, unit, affects FROM compliance_items WHERE id = $1;

-- name: ComplianceValuesOfFirm :many
-- Every version a firm sees (shipped and its own) of the items whose id starts with @prefix,
-- with who added and confirmed it for this firm.
SELECT v.id, v.item_id, v.firm_id, v.amount, v.params, v.effective_from, v.effective_to, v.source, v.note,
       v.added_at, coalesce(a.name, '')::text AS added_by_name,
       c.confirmed_at, coalesce(cu.name, '')::text AS confirmed_by_name
FROM compliance_values v
LEFT JOIN users a ON a.id = v.added_by
LEFT JOIN compliance_confirmations c ON c.value_id = v.id AND c.firm_id = @firm_id
LEFT JOIN users cu ON cu.id = c.confirmed_by
WHERE (v.firm_id IS NULL OR v.firm_id = @firm_id) AND starts_with(v.item_id, @prefix::text)
ORDER BY v.item_id, v.id;

-- name: AddComplianceValue :one
INSERT INTO compliance_values (item_id, firm_id, amount, params, effective_from, effective_to, source, note, added_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING id, added_at;

-- name: ComplianceValueOfFirm :one
SELECT id, item_id FROM compliance_values WHERE id = $1 AND (firm_id IS NULL OR firm_id = $2);

-- name: ConfirmComplianceValue :execrows
INSERT INTO compliance_confirmations (firm_id, value_id, confirmed_by) VALUES ($1, $2, $3)
ON CONFLICT DO NOTHING;

-- name: DueRuleKind :one
SELECT kind FROM due_date_rules WHERE id = $1;

-- name: AffectedPreparedForms :many
-- The current prepared forms of a firm, of the given forms, for months in [from, to], that are
-- not recorded as filed.
SELECT p.id, p.company_id, c.legal_name AS company_name, p.form, p.gstin, p.period
FROM prepared_forms p
JOIN companies c ON c.id = p.company_id
WHERE p.firm_id = @firm_id AND p.form = ANY(@forms::text[])
  AND p.period >= @from_month::text AND p.period <= @to_month::text
  AND p.id = (SELECT max(p2.id) FROM prepared_forms p2
              WHERE p2.company_id = p.company_id AND p2.form = p.form AND p2.gstin = p.gstin AND p2.period = p.period)
  AND NOT EXISTS (SELECT 1 FROM company_filings f
                  WHERE f.company_id = p.company_id AND f.form_code = p.form AND f.scope = p.gstin
                    AND f.period_start = to_date(p.period || '-01', 'YYYY-MM-DD'))
ORDER BY c.legal_name, p.form, p.gstin, p.period;

-- name: AffectedRuns :many
-- The latest reconciliation run of each company, pair, GSTIN and month of a firm, of the given
-- pairs, for months in [from, to].
SELECT r.id, r.company_id, c.legal_name AS company_name, r.pair, r.gstin, r.period
FROM recon_runs r
JOIN companies c ON c.id = r.company_id
WHERE r.firm_id = @firm_id AND r.pair = ANY(@pairs::text[])
  AND r.period >= @from_month::text AND r.period <= @to_month::text
  AND r.id = (SELECT max(r2.id) FROM recon_runs r2
              WHERE r2.company_id = r.company_id AND r2.pair = r.pair AND r2.gstin = r.gstin AND r2.period = r.period)
ORDER BY c.legal_name, r.pair, r.gstin, r.period;

-- name: MarkRecalc :exec
INSERT INTO recalc_needed (firm_id, company_id, kind, ref_id, value_id) VALUES ($1, $2, $3, $4, $5)
ON CONFLICT DO NOTHING;

-- name: RecalcReasons :many
-- Why a prepared form or run needs working out again: the values changed since.
SELECT i.description, v.effective_from, v.added_at
FROM recalc_needed n
JOIN compliance_values v ON v.id = n.value_id
JOIN compliance_items i ON i.id = v.item_id
WHERE n.firm_id = $1 AND n.kind = $2 AND n.ref_id = $3
ORDER BY n.id;
