-- Spec 2, 4d: GST reconciliation (plan 2.6). A run now compares one pair:
--   gstr1            the books' sales against the filed GSTR-1 (step 2)
--   gstr2b           the books' purchases against GSTR-2B, invoice by invoice
--   gstr3b           the prepared GSTR-3B against the filed GSTR-3B, cell by cell
--   prepared_gstr1,  a prepared form against the books as they are now (the backward check:
--   prepared_gstr3b  every figure recalculated from its entries)
--
-- A finding's state compares it with the earlier runs of the same pair, GSTIN and month: new,
-- open (also in the previous run) or reopened (in an earlier run but not the previous one).
-- Findings of the previous run that are gone are counted and listed as closed. affects lists the
-- later forms that use the figure (the forward check), from form_dependencies.
--
-- pg_trgm gives the fuzzy match of invoice numbers (a trusted extension: the database owner adds it).

-- +goose Up
CREATE EXTENSION IF NOT EXISTS pg_trgm;

ALTER TABLE recon_runs
    ADD COLUMN pair text NOT NULL DEFAULT 'gstr1'
        CHECK (pair IN ('gstr1', 'gstr2b', 'gstr3b', 'prepared_gstr1', 'prepared_gstr3b')),
    ALTER COLUMN filed_return_id DROP NOT NULL,
    ADD COLUMN portal_read bigint REFERENCES portal_reads (id),
    ADD COLUMN prepared_form bigint REFERENCES prepared_forms (id),
    ADD COLUMN closed jsonb NOT NULL DEFAULT '[]';
CREATE INDEX recon_runs_pair_idx ON recon_runs (company_id, pair, gstin, period);

ALTER TABLE findings
    ADD COLUMN state text NOT NULL DEFAULT 'new' CHECK (state IN ('new', 'open', 'reopened', 'note')),
    ADD COLUMN affects text[] NOT NULL DEFAULT '{}';

-- Which forms use another form's figures. [ASSUMPTION] needs CA check.
CREATE TABLE form_dependencies (
    form       text NOT NULL,
    depends_on text NOT NULL,
    reason     text NOT NULL,
    PRIMARY KEY (form, depends_on)
);
INSERT INTO form_dependencies (form, depends_on, reason) VALUES
    ('GSTR3B', 'GSTR1', 'its outward supplies (3.1) follow GSTR-1'),
    ('GSTR9', 'GSTR1', 'the annual return adds up the GSTR-1s'),
    ('GSTR3B', 'GSTR2B', 'its ITC (Table 4) follows GSTR-2B'),
    ('PMT06', 'GSTR2B', 'the tax to deposit is net of the ITC in GSTR-2B'),
    ('GSTR9', 'GSTR2B', 'the annual return reports ITC as in GSTR-2B'),
    ('GSTR9', 'GSTR3B', 'the annual return adds up the GSTR-3Bs'),
    ('PMT06', 'GSTR1', 'the tax to deposit follows the outward supplies');

GRANT SELECT ON form_dependencies TO ca_runtime;

-- +goose Down
DROP TABLE form_dependencies;
ALTER TABLE findings DROP COLUMN affects, DROP COLUMN state;
DROP INDEX recon_runs_pair_idx;
ALTER TABLE recon_runs DROP COLUMN closed, DROP COLUMN prepared_form, DROP COLUMN portal_read, DROP COLUMN pair;
DELETE FROM findings WHERE run_id IN (SELECT id FROM recon_runs WHERE filed_return_id IS NULL);
DELETE FROM recon_runs WHERE filed_return_id IS NULL;
ALTER TABLE recon_runs ALTER COLUMN filed_return_id SET NOT NULL;
