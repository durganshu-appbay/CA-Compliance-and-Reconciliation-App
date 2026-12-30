-- name: CreatePush :one
INSERT INTO tally_pushes (firm_id, company_id, finding_id, voucher_type, voucher_date, reference, reference_date,
    party_ledger, narration, proposed_by)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
RETURNING id;

-- name: CreatePushLine :exec
INSERT INTO tally_push_lines (push_id, position, ledger_name, amount_paise) VALUES ($1, $2, $3, $4);

-- name: Push :one
SELECT p.id, p.company_id, p.finding_id, p.voucher_type, p.voucher_date, p.reference, p.reference_date, p.party_ledger,
       p.narration, p.status, p.proposed_at, pu.name AS proposed_by, p.approved_at,
       COALESCE(au.name, '')::text AS approved_by, p.tally_master_id, p.voucher_guid, p.sync_id, p.rerun_id
FROM tally_pushes p
JOIN users pu ON pu.id = p.proposed_by
LEFT JOIN users au ON au.id = p.approved_by
WHERE p.id = $1 AND p.company_id = $2 AND p.firm_id = $3;

-- name: Pushes :many
SELECT p.id, p.company_id, p.finding_id, p.voucher_type, p.voucher_date, p.reference, p.reference_date, p.party_ledger,
       p.narration, p.status, p.proposed_at, pu.name AS proposed_by, p.approved_at,
       COALESCE(au.name, '')::text AS approved_by, p.tally_master_id, p.voucher_guid, p.sync_id, p.rerun_id
FROM tally_pushes p
JOIN users pu ON pu.id = p.proposed_by
LEFT JOIN users au ON au.id = p.approved_by
WHERE p.company_id = $1 AND p.firm_id = $2
ORDER BY p.proposed_at DESC, p.id DESC;

-- name: PushLines :many
SELECT push_id, position, ledger_name, amount_paise FROM tally_push_lines
WHERE push_id = ANY(@push_ids::bigint[]) ORDER BY push_id, position;

-- name: PushLog :many
SELECT l.push_id, l.at, u.name AS user_name, l.outcome, l.reply FROM tally_push_log l
JOIN users u ON u.id = l.user_id
WHERE l.push_id = ANY(@push_ids::bigint[]) ORDER BY l.push_id, l.at, l.id;

-- name: SetPushStatus :execrows
-- Moves a push on only from the status it is expected to be in, so two clicks cannot both act.
UPDATE tally_pushes SET status = @status,
    approved_by = CASE WHEN @status = 'approved' THEN sqlc.narg(user_id) ELSE approved_by END,
    approved_at = CASE WHEN @status = 'approved' THEN now() ELSE approved_at END
WHERE id = @id AND status = @from_status;

-- name: SetPushCreated :exec
UPDATE tally_pushes SET status = 'pushed', tally_master_id = $2 WHERE id = $1;

-- name: SetPushConfirmed :exec
UPDATE tally_pushes SET status = 'confirmed', voucher_guid = $2, sync_id = $3 WHERE id = $1;

-- name: SetPushRerun :exec
UPDATE tally_pushes SET rerun_id = $2 WHERE id = $1;

-- name: LogPush :exec
INSERT INTO tally_push_log (firm_id, push_id, user_id, request, outcome, reply) VALUES ($1, $2, $3, $4, $5, $6);

-- name: LedgerForPush :one
-- A ledger Tally has now, with its GSTIN, by name.
SELECT name, gstin FROM tally_ledgers WHERE company_id = $1 AND name = $2 AND deleted_at IS NULL;

-- name: VoucherByMasterID :one
SELECT guid, narration FROM book_vouchers WHERE company_id = $1 AND master_id = $2 AND deleted_at IS NULL;

-- name: FindingRun :one
-- The run a finding was found in, for running the same reconciliation again.
SELECT r.pair, r.gstin, r.period, f.kind, f.field, f.match_key, f.message FROM findings f
JOIN recon_runs r ON r.id = f.run_id
WHERE f.id = $1 AND r.company_id = $2 AND r.firm_id = $3;

-- name: PushLedgerNames :many
SELECT name FROM tally_ledgers WHERE company_id = $1 AND deleted_at IS NULL ORDER BY name;

-- name: LockPush :one
SELECT status FROM tally_pushes WHERE id = $1 AND company_id = $2 AND firm_id = $3 FOR UPDATE;

-- name: CurrentFindings :many
-- The findings of the latest run of each reconciliation, for choosing which one an entry corrects.
SELECT f.id, r.pair, r.gstin, r.period, f.message FROM findings f
JOIN recon_runs r ON r.id = f.run_id
WHERE r.company_id = $1 AND r.firm_id = $2 AND f.state <> 'note'
  AND r.id = (SELECT max(r2.id) FROM recon_runs r2
              WHERE r2.company_id = r.company_id AND r2.pair = r.pair AND r2.gstin = r.gstin AND r2.period = r.period)
ORDER BY r.period DESC, r.pair, f.id;
