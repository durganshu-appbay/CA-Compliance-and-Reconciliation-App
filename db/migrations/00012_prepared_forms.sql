-- Spec 2, 4c: GST forms prepared from the synced books and the uploaded GSTR-2B (plan 2.3).
--
-- Each preparation is a new prepared_forms row; the newest one for a form, GSTIN and period is
-- the current one, older ones stay as they were. Every field records where its value came from
-- (sources: the vouchers or GSTR-2B lines, and the formula). A field the app cannot work out is
-- stored with paise NULL: the screen highlights it and a person enters it by hand (recorded in
-- entered_by, entered_at and the audit log). Derived fields (formula 'sum of ...') are worked out
-- again whenever a field they use is entered.
--
-- status follows plan 2.3: draft, then under_review when sent to Spec 3.

-- +goose Up

CREATE TABLE prepared_forms (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    firm_id      bigint      NOT NULL REFERENCES firms (id),
    company_id   bigint      NOT NULL REFERENCES companies (id),
    form         text        NOT NULL CHECK (form IN ('GSTR1', 'GSTR3B', 'PMT06')),
    gstin        text        NOT NULL,
    period       text        NOT NULL CHECK (period ~ '^[0-9]{4}-(0[1-9]|1[0-2])$'),
    sync_id      bigint      NOT NULL REFERENCES tally_syncs (id),
    gstr2b_read  bigint      REFERENCES portal_reads (id),
    status       text        NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'under_review')),
    output       jsonb       NOT NULL DEFAULT '{}', -- the portal JSON as prepared (GSTR-1), else {}
    notes        jsonb       NOT NULL DEFAULT '[]', -- what was not prepared, in words
    prepared_by  bigint      NOT NULL REFERENCES users (id),
    prepared_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX prepared_forms_company_idx ON prepared_forms (company_id, form, gstin, period);

CREATE TABLE prepared_form_fields (
    form_id    bigint      NOT NULL REFERENCES prepared_forms (id),
    position   integer     NOT NULL,
    key        text        NOT NULL,
    section    text        NOT NULL,
    label      text        NOT NULL,
    paise      bigint,
    formula    text        NOT NULL,
    inputs     text[]      NOT NULL DEFAULT '{}', -- for a derived field: the keys it adds (or, with '-', subtracts)
    sources    jsonb       NOT NULL DEFAULT '[]',
    entered_by bigint      REFERENCES users (id),
    entered_at timestamptz,
    PRIMARY KEY (form_id, key),
    CHECK ((entered_by IS NULL) = (entered_at IS NULL))
);

-- B2CL: an inter-State sale to an unregistered person above this invoice value goes to B2CL,
-- otherwise to B2CS. [ASSUMPTION] Values entered from memory (Notification 12/2024-CT lowered the
-- limit from Rs 2.5 lakh to Rs 1 lakh from 1 August 2024): needs CA check.
INSERT INTO thresholds (key, description, unit, value, effective_from, effective_to, source) VALUES
    ('gstr1_b2cl_min', 'GSTR-1 B2CL: inter-State invoice value to an unregistered person above', 'paise',
        25000000, NULL, '2024-07-31', 'From memory (before Notification 12/2024-CT); needs CA check'),
    ('gstr1_b2cl_min', 'GSTR-1 B2CL: inter-State invoice value to an unregistered person above', 'paise',
        10000000, '2024-08-01', NULL, 'From memory (Notification 12/2024-CT); needs CA check');

GRANT SELECT, INSERT ON prepared_forms, prepared_form_fields TO ca_runtime;
GRANT UPDATE (status) ON prepared_forms TO ca_runtime;
GRANT UPDATE (paise, entered_by, entered_at) ON prepared_form_fields TO ca_runtime;

-- +goose Down
DELETE FROM thresholds WHERE key = 'gstr1_b2cl_min';
DROP TABLE prepared_form_fields;
DROP TABLE prepared_forms;
