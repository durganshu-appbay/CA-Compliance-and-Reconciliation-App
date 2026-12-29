-- Spec 2, 4e: the liability ledger (plan 2.6 step 4). For each tax and month: due (from the
-- books), paid (payment vouchers in the books), outstanding carried forward, and interest on
-- what was paid late. Due dates come from due_date_rules (GSTR3B monthly, TDS_CHALLAN).
--
-- Rates are data with effective dates. [ASSUMPTION] Entered from memory on 2026-12-29, as the
-- developer agreed, and "needs CA check" until a CA confirms them:
--   GST interest on tax paid late: 18% a year (CGST Act section 50(1))
--   TDS interest on tax deducted but paid late: 1.5% a month or part of a month
--     (Income-tax Act 1961 section 201(1A)(ii); the 2025 Act's section is not confirmed)

-- +goose Up
CREATE TABLE tax_rates (
    id             bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    key            text    NOT NULL CHECK (key ~ '^[a-z0-9_]+$'),
    description    text    NOT NULL,
    unit           text    NOT NULL CHECK (unit IN ('bp_per_year', 'bp_per_month', 'bp')),
    value          bigint, -- NULL: not yet entered
    effective_from date,
    effective_to   date,
    source         text    NOT NULL,
    ca_checked     boolean NOT NULL DEFAULT false
);
INSERT INTO tax_rates (key, description, unit, value, effective_from, source) VALUES
    ('gst_interest_late_payment', 'GST: interest on tax paid after the due date', 'bp_per_year', 1800, '2017-07-01',
        'CGST Act section 50(1), from memory; needs CA check'),
    ('tds_interest_late_payment', 'TDS: interest on tax deducted but paid after the due date, per month or part', 'bp_per_month', 150, NULL,
        'Income-tax Act 1961 section 201(1A)(ii), from memory; the 2025 Act section not confirmed; needs CA check');
GRANT SELECT ON tax_rates TO ca_runtime;

ALTER TABLE recon_runs DROP CONSTRAINT recon_runs_pair_check;
ALTER TABLE recon_runs ADD CONSTRAINT recon_runs_pair_check
    CHECK (pair IN ('gstr1', 'gstr2b', 'gstr3b', 'prepared_gstr1', 'prepared_gstr3b', 'liability'));

INSERT INTO form_dependencies (form, depends_on, reason) VALUES
    ('GSTR3B', 'LIABILITY', 'interest on tax paid late goes in Table 5.1'),
    ('TDS_RETURN', 'LIABILITY', 'the quarterly TDS return reports the challans and interest');

-- +goose Down
DELETE FROM form_dependencies WHERE depends_on = 'LIABILITY';
DELETE FROM findings WHERE run_id IN (SELECT id FROM recon_runs WHERE pair = 'liability');
DELETE FROM recon_runs WHERE pair = 'liability';
ALTER TABLE recon_runs DROP CONSTRAINT recon_runs_pair_check;
ALTER TABLE recon_runs ADD CONSTRAINT recon_runs_pair_check
    CHECK (pair IN ('gstr1', 'gstr2b', 'gstr3b', 'prepared_gstr1', 'prepared_gstr3b'));
DROP TABLE tax_rates;
