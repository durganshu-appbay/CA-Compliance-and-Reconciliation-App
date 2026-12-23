-- name: CompanyInFirm :one
SELECT EXISTS (SELECT 1 FROM companies WHERE id = $1 AND firm_id = $2);

-- name: StateCodesByName :many
SELECT code, lower(name)::text AS name FROM gst_states;

-- name: CreateTallyPull :one
INSERT INTO tally_pulls (firm_id, company_id, from_date, to_date, pulled_by, voucher_count)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id;

-- name: CreateVoucher :one
INSERT INTO vouchers (firm_id, company_id, fy, pull_id, tally_guid, voucher_type, voucher_number,
                      voucher_date, party_name, party_gstin, place_of_supply)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)
RETURNING id;

-- name: CreateVoucherLine :exec
INSERT INTO voucher_lines (voucher_id, ledger_name, kind, rate_bp, amount_paise)
VALUES ($1, $2, $3, $4, $5);
