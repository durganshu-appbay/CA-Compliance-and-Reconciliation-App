-- Files users upload (follow-up C of 2026-12-30).
--
-- gstr3b_checks / gstr3b_checked_values: a person checks the figures read from a filed GSTR-3B
-- PDF beside the PDF, corrects them, or types them in when the layout was not recognised (then the
-- read has no GSTIN and the check says which). Reconciliation uses only checked figures, from the
-- newest check. Each figure records whether it was read, corrected or typed. Insert-only.

-- TDS_CSI: the challan file (.csi) a person downloads from the e-filing portal for the company's TAN,
-- uploaded on the TDS tab for a quarter (period: the quarter's first month) and passed unchanged to
-- FVU. It is never asked for in the document checklist (condition false).

-- +goose Up
INSERT INTO document_requirements (code, name, grouping, condition, not_in_tally, position) VALUES
    ('TDS_CSI', 'Challan file (.csi) for the TDS statement', 'monthly', 'false', false, 45);

CREATE TABLE gstr3b_checks (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    firm_id    bigint      NOT NULL REFERENCES firms (id),
    read_id    bigint      NOT NULL REFERENCES portal_reads (id),
    gstin      text        NOT NULL,
    checked_by bigint      NOT NULL REFERENCES users (id),
    checked_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX gstr3b_checks_read_idx ON gstr3b_checks (read_id);

CREATE TABLE gstr3b_checked_values (
    check_id bigint NOT NULL REFERENCES gstr3b_checks (id),
    tbl      text   NOT NULL,
    row_key  text   NOT NULL,
    col      text   NOT NULL,
    place    text   NOT NULL DEFAULT '',
    label    text   NOT NULL DEFAULT '',
    paise    bigint, -- NULL: blank
    origin   text   NOT NULL CHECK (origin IN ('read', 'corrected', 'typed')),
    PRIMARY KEY (check_id, tbl, row_key, col, place)
);

GRANT SELECT, INSERT ON gstr3b_checks, gstr3b_checked_values TO ca_runtime;

-- ESIC_TEMPLATE: the ESIC portal's blank monthly contribution template (saved as .xlsx), uploaded on the
-- Payroll tab. esic_template_mappings: which of our fields goes in each of its columns, confirmed
-- once by a person for a template's headers (fingerprint); a template with other headers is
-- matched again. Insert-only: the newest confirmation of a fingerprint is used.
INSERT INTO document_requirements (code, name, grouping, condition, not_in_tally, position) VALUES
    ('ESIC_TEMPLATE', 'ESIC monthly contribution template (blank, from the portal)', 'once', 'false', false, 46);

CREATE TABLE esic_template_mappings (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    firm_id      bigint      NOT NULL REFERENCES firms (id),
    company_id   bigint      NOT NULL REFERENCES companies (id),
    fingerprint  text        NOT NULL,
    headers      jsonb       NOT NULL, -- the template's column headers, in order
    fields       jsonb       NOT NULL, -- our field for each column, in order; "" leaves it empty
    confirmed_by bigint      NOT NULL REFERENCES users (id),
    confirmed_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX esic_template_mappings_idx ON esic_template_mappings (company_id, fingerprint);

-- What the portal said about a file made by the app (ECR, ESIC, TDS statement), recorded by a
-- person: so we learn whether the portals accept them. Insert-only; the newest is shown.
CREATE TABLE portal_submission_results (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    firm_id     bigint      NOT NULL REFERENCES firms (id),
    company_id  bigint      NOT NULL REFERENCES companies (id),
    kind        text        NOT NULL CHECK (kind IN ('ecr', 'esic', 'tds')),
    period      text        NOT NULL CHECK (period ~ '^[0-9]{4}-[0-9]{2}( Q[1-4])?$'), -- a month, or "2026-27 Q1"
    result      text        NOT NULL CHECK (result IN ('accepted', 'rejected')),
    note        text        NOT NULL DEFAULT '',
    recorded_by bigint      NOT NULL REFERENCES users (id),
    recorded_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX portal_submission_results_idx ON portal_submission_results (company_id, kind, period);

GRANT SELECT, INSERT ON esic_template_mappings, portal_submission_results TO ca_runtime;

-- +goose Down
DROP TABLE portal_submission_results;
DROP TABLE esic_template_mappings;
DELETE FROM company_documents WHERE document_code = 'ESIC_TEMPLATE';
DELETE FROM document_requirements WHERE code = 'ESIC_TEMPLATE';
DELETE FROM company_documents WHERE document_code = 'TDS_CSI';
DELETE FROM document_requirements WHERE code = 'TDS_CSI';
DROP TABLE gstr3b_checked_values;
DROP TABLE gstr3b_checks;
