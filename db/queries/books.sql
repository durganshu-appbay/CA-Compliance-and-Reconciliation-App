-- name: TallyLink :one
SELECT company_id, tally_guid, tally_name, books_from, linked_at FROM tally_links
WHERE company_id = $1 AND firm_id = $2;

-- name: CreateTallyLink :exec
INSERT INTO tally_links (company_id, firm_id, tally_guid, tally_name, books_from, linked_by)
VALUES ($1, $2, $3, $4, $5, $6);

-- name: UpdateTallyLink :exec
UPDATE tally_links SET tally_name = $2, books_from = $3 WHERE company_id = $1;

-- name: TallyGUIDLinkedElsewhere :one
SELECT EXISTS (SELECT 1 FROM tally_links WHERE firm_id = $1 AND tally_guid = $2 AND company_id <> $3);

-- name: LastSyncMark :one
-- The mark of the last successful sync of a financial year; a changes sync reads past it.
SELECT alter_mark FROM tally_syncs
WHERE company_id = $1 AND fy = $2 AND status = 'ok'
ORDER BY finished_at DESC, id DESC
LIMIT 1;

-- name: CreateTallySync :one
INSERT INTO tally_syncs (firm_id, company_id, fy, kind, status, error, alter_mark, added, changed, deleted,
                         started_by, started_at)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
RETURNING id;

-- name: RecentSyncs :many
SELECT s.id, s.fy, s.kind, s.status, s.error, s.added, s.changed, s.deleted, s.started_at, s.finished_at,
       coalesce(u.name, '')::text AS started_by_name
FROM tally_syncs s
LEFT JOIN users u ON u.id = s.started_by
WHERE s.company_id = $1 AND s.firm_id = $2
ORDER BY s.finished_at DESC, s.id DESC
LIMIT 10;

-- name: SyncedYears :many
-- Financial years with a successful full sync.
SELECT DISTINCT fy FROM tally_syncs WHERE company_id = $1 AND kind = 'full' AND status = 'ok' ORDER BY fy;

-- name: UpsertTallyGroup :exec
INSERT INTO tally_groups (firm_id, company_id, guid, name, parent, primary_group, is_revenue, alter_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
ON CONFLICT (company_id, guid) DO UPDATE
SET name = excluded.name, parent = excluded.parent, primary_group = excluded.primary_group,
    is_revenue = excluded.is_revenue, alter_id = excluded.alter_id, deleted_at = NULL;

-- name: MarkGroupsDeleted :exec
UPDATE tally_groups SET deleted_at = now()
WHERE company_id = $1 AND deleted_at IS NULL AND NOT (guid = ANY (@present::text[]));

-- name: UpsertTallyLedger :exec
INSERT INTO tally_ledgers (firm_id, company_id, guid, name, parent, primary_group, opening_paise, pan, gstin,
                           gst_reg_type, state, tax_type, gst_duty_head, bill_wise, alter_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)
ON CONFLICT (company_id, guid) DO UPDATE
SET name = excluded.name, parent = excluded.parent, primary_group = excluded.primary_group,
    opening_paise = excluded.opening_paise, pan = excluded.pan, gstin = excluded.gstin,
    gst_reg_type = excluded.gst_reg_type, state = excluded.state, tax_type = excluded.tax_type,
    gst_duty_head = excluded.gst_duty_head, bill_wise = excluded.bill_wise, alter_id = excluded.alter_id,
    deleted_at = NULL;

-- name: MarkLedgersDeleted :exec
UPDATE tally_ledgers SET deleted_at = now()
WHERE company_id = $1 AND deleted_at IS NULL AND NOT (guid = ANY (@present::text[]));

-- name: UpsertTallyStockItem :exec
INSERT INTO tally_stock_items (firm_id, company_id, guid, name, parent, unit, alter_id)
VALUES ($1, $2, $3, $4, $5, $6, $7)
ON CONFLICT (company_id, guid) DO UPDATE
SET name = excluded.name, parent = excluded.parent, unit = excluded.unit, alter_id = excluded.alter_id,
    deleted_at = NULL;

-- name: MarkStockItemsDeleted :exec
UPDATE tally_stock_items SET deleted_at = now()
WHERE company_id = $1 AND deleted_at IS NULL AND NOT (guid = ANY (@present::text[]));

-- name: DeleteGSTRates :exec
DELETE FROM tally_gst_rates WHERE company_id = $1;

-- name: CreateGSTRates :copyfrom
INSERT INTO tally_gst_rates (firm_id, company_id, master_guid, applicable_from, taxability, hsn, igst_bp, cgst_bp, sgst_bp)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: StoredVouchers :many
-- Every voucher the app holds for the company, to compare with what Tally sends.
SELECT id, guid, alter_id, fy, (deleted_at IS NOT NULL)::boolean AS deleted FROM book_vouchers WHERE company_id = $1;

-- name: SaveVoucherVersion :exec
-- Keeps a voucher as it is now, with its lines, before a sync changes or deletes it.
INSERT INTO book_voucher_versions (firm_id, voucher_id, alter_id, reason, data, sync_id)
SELECT v.firm_id, v.id, v.alter_id, @reason::text,
       jsonb_build_object(
           'voucher', to_jsonb(v) - 'id' - 'firm_id' - 'company_id' - 'sync_id',
           'lines', coalesce((SELECT jsonb_agg(jsonb_build_object('ledger', l.ledger_name, 'amountPaise', l.amount_paise,
                                  'bills', coalesce((SELECT jsonb_agg(jsonb_build_object('name', b.bill_name, 'type', b.bill_type,
                                                         'creditPeriod', b.credit_period, 'amountPaise', b.amount_paise))
                                                     FROM book_bill_refs b WHERE b.voucher_id = v.id AND b.line_position = l.position), '[]'))
                                  ORDER BY l.position)
                              FROM book_lines l WHERE l.voucher_id = v.id), '[]'),
           'items', coalesce((SELECT jsonb_agg(jsonb_build_object('item', i.item_name, 'quantity', i.quantity, 'rate', i.rate,
                                  'amountPaise', i.amount_paise, 'ledger', i.ledger_name) ORDER BY i.position)
                              FROM book_items i WHERE i.voucher_id = v.id), '[]')),
       @sync_id::bigint
FROM book_vouchers v WHERE v.id = @voucher_id::bigint;

-- name: DeleteVoucherChildren :exec
-- Lines cascade to their bill references.
WITH items AS (DELETE FROM book_items WHERE book_items.voucher_id = $1)
DELETE FROM book_lines WHERE book_lines.voucher_id = $1;

-- name: UpsertBookVoucher :one
INSERT INTO book_vouchers (firm_id, company_id, fy, guid, master_id, alter_id, voucher_type, base_type, voucher_number,
                           voucher_date, reference, reference_date, party_name, party_gstin, place_of_supply,
                           place_of_supply_name, narration, cancelled, optional, sync_id)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20)
ON CONFLICT (company_id, guid) DO UPDATE
SET fy = excluded.fy, master_id = excluded.master_id, alter_id = excluded.alter_id,
    voucher_type = excluded.voucher_type, base_type = excluded.base_type, voucher_number = excluded.voucher_number,
    voucher_date = excluded.voucher_date, reference = excluded.reference, reference_date = excluded.reference_date,
    party_name = excluded.party_name, party_gstin = excluded.party_gstin, place_of_supply = excluded.place_of_supply,
    place_of_supply_name = excluded.place_of_supply_name, narration = excluded.narration,
    cancelled = excluded.cancelled, optional = excluded.optional, sync_id = excluded.sync_id, deleted_at = NULL
RETURNING id;

-- name: MarkVoucherDeleted :exec
UPDATE book_vouchers SET deleted_at = now(), sync_id = $2 WHERE id = $1;

-- name: CreateBookLines :copyfrom
INSERT INTO book_lines (voucher_id, position, ledger_name, amount_paise) VALUES ($1, $2, $3, $4);

-- name: CreateBookBillRefs :copyfrom
INSERT INTO book_bill_refs (voucher_id, line_position, bill_name, bill_type, credit_period, amount_paise)
VALUES ($1, $2, $3, $4, $5, $6);

-- name: CreateBookItems :copyfrom
INSERT INTO book_items (voucher_id, position, item_name, quantity, rate, amount_paise, ledger_name)
VALUES ($1, $2, $3, $4, $5, $6, $7);

-- name: BookLedgers :many
-- Current ledgers, with whether their group's balances close to profit and loss each year.
SELECT l.guid, l.name, l.parent, l.primary_group, l.opening_paise,
       coalesce((SELECT g.is_revenue FROM tally_groups g
                 WHERE g.company_id = l.company_id AND g.name = l.primary_group AND g.deleted_at IS NULL
                 LIMIT 1), false)::boolean AS is_revenue
FROM tally_ledgers l
WHERE l.company_id = $1 AND l.deleted_at IS NULL
ORDER BY l.name;

-- name: LedgerMovements :many
-- Debits and credits by ledger and month, for vouchers dated before a date that count in the
-- books: not cancelled, not optional, not deleted.
SELECT l.ledger_name, date_trunc('month', v.voucher_date)::date AS month,
       coalesce(sum(l.amount_paise) FILTER (WHERE l.amount_paise < 0), 0)::bigint AS debit_paise,
       coalesce(sum(l.amount_paise) FILTER (WHERE l.amount_paise > 0), 0)::bigint AS credit_paise
FROM book_lines l
JOIN book_vouchers v ON v.id = l.voucher_id
WHERE v.company_id = $1 AND v.deleted_at IS NULL AND NOT v.cancelled AND NOT v.optional
  AND v.voucher_date < @before::date
GROUP BY l.ledger_name, month;

-- name: BillRefsBefore :many
SELECT v.voucher_date, v.voucher_type, v.voucher_number, l.ledger_name, b.bill_name, b.bill_type,
       b.credit_period, b.amount_paise
FROM book_bill_refs b
JOIN book_lines l ON l.voucher_id = b.voucher_id AND l.position = b.line_position
JOIN book_vouchers v ON v.id = b.voucher_id
WHERE v.company_id = $1 AND v.deleted_at IS NULL AND NOT v.cancelled AND NOT v.optional
  AND v.voucher_date < @before::date
ORDER BY v.voucher_date, v.id, b.id;

-- name: LedgerCategoryList :many
-- Each current ledger with its category from a person, and from the most specific rule.
SELECT l.guid, l.name, l.parent, l.primary_group,
       coalesce(c.category, '')::text AS chosen,
       coalesce(u.name, '')::text AS chosen_by,
       coalesce((SELECT r.category FROM ledger_category_rules r
                 WHERE r.primary_group = l.primary_group
                   AND (r.tax_type IS NULL OR r.tax_type = l.tax_type)
                   AND (r.gst_duty_head IS NULL OR r.gst_duty_head = l.gst_duty_head)
                 ORDER BY (r.tax_type IS NOT NULL)::int + (r.gst_duty_head IS NOT NULL)::int DESC
                 LIMIT 1), '')::text AS by_rule
FROM tally_ledgers l
LEFT JOIN ledger_category_choices c ON c.company_id = l.company_id AND c.ledger_guid = l.guid
LEFT JOIN users u ON u.id = c.confirmed_by
WHERE l.company_id = $1 AND l.deleted_at IS NULL
ORDER BY l.name;

-- name: LedgerCategoryOptions :many
SELECT code, label FROM ledger_categories ORDER BY label;

-- name: CurrentLedgerExists :one
SELECT EXISTS (SELECT 1 FROM tally_ledgers WHERE company_id = $1 AND guid = $2 AND deleted_at IS NULL);

-- name: LedgerCategoryChoice :one
SELECT category FROM ledger_category_choices WHERE company_id = $1 AND ledger_guid = $2;

-- name: SetLedgerCategory :exec
INSERT INTO ledger_category_choices (company_id, firm_id, ledger_guid, category, confirmed_by)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (company_id, ledger_guid) DO UPDATE
SET category = excluded.category, confirmed_by = excluded.confirmed_by, confirmed_at = now();

-- name: AllTallyLinks :many
-- Every linked company of every firm, for the scheduled sync.
SELECT company_id, firm_id FROM tally_links ORDER BY firm_id, company_id;

-- name: SaveCategorySuggestion :exec
INSERT INTO ledger_category_suggestions (firm_id, company_id, ledger_guid, category, model)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (company_id, ledger_guid) DO UPDATE SET category = excluded.category, model = excluded.model,
    suggested_at = now();

-- name: CategorySuggestions :many
SELECT ledger_guid, category FROM ledger_category_suggestions WHERE company_id = $1;

-- name: PartyNames :many
-- Names that must not reach the language model: the company's own, and its parties'.
SELECT name FROM tally_ledgers
WHERE company_id = @company_id AND primary_group IN ('Sundry Debtors', 'Sundry Creditors') AND deleted_at IS NULL
UNION SELECT legal_name FROM companies WHERE id = @company_id;
