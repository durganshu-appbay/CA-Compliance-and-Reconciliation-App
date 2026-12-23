-- Spec 1, 1.2: company details. A company can be saved with details missing; the app lists
-- what is still required. Unknown text is '' and unknown dates are NULL.

-- +goose Up
ALTER TABLE companies
    ADD COLUMN trade_name          text NOT NULL DEFAULT '',
    -- CIN of a company, or LLPIN of an LLP
    ADD COLUMN cin                 text NOT NULL DEFAULT ''
        CHECK (cin = '' OR cin ~ '^[LU][0-9]{5}[A-Z]{2}[0-9]{4}[A-Z]{3}[0-9]{6}$' OR cin ~ '^[A-Z]{3}-[0-9]{4}$'),
    ADD COLUMN incorporation_date  date,
    ADD COLUMN tan                 text NOT NULL DEFAULT '' CHECK (tan = '' OR tan ~ '^[A-Z]{4}[0-9]{5}[A-Z]$'),
    ADD COLUMN registered_address  text NOT NULL DEFAULT '',
    ADD COLUMN registered_state    text REFERENCES gst_states (code),
    ADD COLUMN email               text NOT NULL DEFAULT '',
    ADD COLUMN phone               text NOT NULL DEFAULT '',
    ADD COLUMN accounting_software text NOT NULL DEFAULT ''
        CHECK (accounting_software IN ('', 'tally', 'other', 'none')),
    ADD COLUMN books_up_to         date,
    ADD COLUMN auditor_name        text NOT NULL DEFAULT '',
    ADD COLUMN auditor_firm_reg_no text NOT NULL DEFAULT '',
    ADD COLUMN auditor_email       text NOT NULL DEFAULT '',
    -- incremented on every edit; an edit based on an older version is refused
    ADD COLUMN version             integer NOT NULL DEFAULT 1;

ALTER TABLE company_gstins
    ADD COLUMN registration_type text NOT NULL DEFAULT ''
        CHECK (registration_type IN ('', 'regular', 'composition', 'isd', 'sez', 'casual', 'other')),
    ADD COLUMN filing_frequency  text NOT NULL DEFAULT ''
        CHECK (filing_frequency IN ('', 'monthly', 'qrmp'));

-- PF, ESIC, PT and LWF registrations (PT and LWF per state), Udyam, IEC, DPIIT.
CREATE TABLE company_registrations (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    firm_id    bigint NOT NULL REFERENCES firms (id),
    company_id bigint NOT NULL REFERENCES companies (id),
    kind       text   NOT NULL CHECK (kind IN ('pf', 'esic', 'pt', 'lwf', 'udyam', 'iec', 'dpiit')),
    number     text   NOT NULL CHECK (number <> ''),
    state_code text   REFERENCES gst_states (code),
    CHECK ((kind IN ('pt', 'lwf')) = (state_code IS NOT NULL))
);
CREATE INDEX company_registrations_company_idx ON company_registrations (company_id);

CREATE TABLE company_directors (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    firm_id     bigint NOT NULL REFERENCES firms (id),
    company_id  bigint NOT NULL REFERENCES companies (id),
    position    integer NOT NULL,
    name        text   NOT NULL CHECK (name <> ''),
    din         text   NOT NULL DEFAULT '' CHECK (din = '' OR din ~ '^[0-9]{8}$'),
    pan         text   NOT NULL DEFAULT '' CHECK (pan = '' OR pan ~ '^[A-Z]{5}[0-9]{4}[A-Z]$'),
    designation text   NOT NULL DEFAULT '',
    email       text   NOT NULL DEFAULT '',
    mobile      text   NOT NULL DEFAULT '' CHECK (mobile = '' OR mobile ~ '^[6-9][0-9]{9}$')
);
CREATE INDEX company_directors_company_idx ON company_directors (company_id);

-- Authorised signatories and digital signature (DSC) holders.
CREATE TABLE company_signatories (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    firm_id     bigint  NOT NULL REFERENCES firms (id),
    company_id  bigint  NOT NULL REFERENCES companies (id),
    position    integer NOT NULL,
    name        text    NOT NULL CHECK (name <> ''),
    authorised  boolean NOT NULL DEFAULT false,
    has_dsc     boolean NOT NULL DEFAULT false,
    dsc_expiry  date,
    CHECK (has_dsc OR dsc_expiry IS NULL)
);
CREATE INDEX company_signatories_company_idx ON company_signatories (company_id);

GRANT UPDATE ON company_gstins TO ca_runtime;
GRANT SELECT, INSERT, UPDATE, DELETE ON company_registrations, company_directors, company_signatories TO ca_runtime;

-- +goose Down
DROP TABLE company_signatories;
DROP TABLE company_directors;
DROP TABLE company_registrations;
REVOKE UPDATE ON company_gstins FROM ca_runtime;
ALTER TABLE company_gstins DROP COLUMN filing_frequency, DROP COLUMN registration_type;
ALTER TABLE companies
    DROP COLUMN version, DROP COLUMN auditor_email, DROP COLUMN auditor_firm_reg_no, DROP COLUMN auditor_name,
    DROP COLUMN books_up_to, DROP COLUMN accounting_software, DROP COLUMN phone, DROP COLUMN email,
    DROP COLUMN registered_state, DROP COLUMN registered_address, DROP COLUMN tan,
    DROP COLUMN incorporation_date, DROP COLUMN cin, DROP COLUMN trade_name;
