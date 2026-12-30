-- Spec 2, 4i: annual forms (plan 2.5, 2.6). The filed ITR is uploaded on the Documents tab as
-- the ITR JSON; an ITR-6 (companies) is read on upload, other ITRs are stored, not read yet (portal_reads kind 'itr', period the financial year); the
-- reconciliation pair 'itr6' compares it with the trial balance from the Tally books. Other filed
-- annual forms (AOC-4, MGT-7, the tax audit report) are stored, not read yet.

-- +goose Up
ALTER TABLE portal_reads DROP CONSTRAINT portal_reads_kind_check;
ALTER TABLE portal_reads ADD CONSTRAINT portal_reads_kind_check
    CHECK (kind IN ('gstr1', 'gstr3b', 'gstr2b', 'form26as', 'salary_register', 'itr', 'not_read'));

INSERT INTO document_requirements (code, name, grouping, condition, not_in_tally, position) VALUES
    ('ITR_FILED', 'Filed income-tax return (ITR JSON)', 'yearly', 'true', false, 36),
    ('ANNUAL_FILED', 'Other filed annual forms (AOC-4, MGT-7, tax audit report)', 'yearly', 'true', false, 37);

ALTER TABLE recon_runs DROP CONSTRAINT recon_runs_pair_check;
ALTER TABLE recon_runs ADD CONSTRAINT recon_runs_pair_check
    CHECK (pair IN ('gstr1', 'gstr2b', 'gstr3b', 'prepared_gstr1', 'prepared_gstr3b', 'liability', 'tds_rates', 'form168', 'itr6'));

-- +goose Down
DELETE FROM findings WHERE run_id IN (SELECT id FROM recon_runs WHERE pair = 'itr6');
DELETE FROM recon_runs WHERE pair = 'itr6';
ALTER TABLE recon_runs DROP CONSTRAINT recon_runs_pair_check;
ALTER TABLE recon_runs ADD CONSTRAINT recon_runs_pair_check
    CHECK (pair IN ('gstr1', 'gstr2b', 'gstr3b', 'prepared_gstr1', 'prepared_gstr3b', 'liability', 'tds_rates', 'form168'));
DELETE FROM portal_reads WHERE kind = 'itr';
ALTER TABLE portal_reads DROP CONSTRAINT portal_reads_kind_check;
ALTER TABLE portal_reads ADD CONSTRAINT portal_reads_kind_check
    CHECK (kind IN ('gstr1', 'gstr3b', 'gstr2b', 'form26as', 'salary_register', 'not_read'));
DELETE FROM document_requirements WHERE code IN ('ITR_FILED', 'ANNUAL_FILED');
