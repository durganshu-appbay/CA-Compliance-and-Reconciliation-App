-- Step 2 first slice: Tally sales vouchers, filed GSTR-1 and reconciliation findings.
-- Tally pulls, filed returns and findings are evidence: each is a snapshot that is added,
-- never changed, so ca_runtime gets SELECT and INSERT only on them.

-- +goose Up

-- GST state codes, used to turn Tally's place-of-supply state name into the code the GST
-- return uses. Reference data, not a tax rule. Needs a check against the GST portal's list.
CREATE TABLE gst_states (
    code text PRIMARY KEY CHECK (code ~ '^[0-9]{2}$'),
    name text NOT NULL UNIQUE
);
INSERT INTO gst_states (code, name) VALUES
    ('01', 'Jammu and Kashmir'), ('02', 'Himachal Pradesh'), ('03', 'Punjab'), ('04', 'Chandigarh'),
    ('05', 'Uttarakhand'), ('06', 'Haryana'), ('07', 'Delhi'), ('08', 'Rajasthan'),
    ('09', 'Uttar Pradesh'), ('10', 'Bihar'), ('11', 'Sikkim'), ('12', 'Arunachal Pradesh'),
    ('13', 'Nagaland'), ('14', 'Manipur'), ('15', 'Mizoram'), ('16', 'Tripura'),
    ('17', 'Meghalaya'), ('18', 'Assam'), ('19', 'West Bengal'), ('20', 'Jharkhand'),
    ('21', 'Odisha'), ('22', 'Chhattisgarh'), ('23', 'Madhya Pradesh'), ('24', 'Gujarat'),
    ('26', 'Dadra and Nagar Haveli and Daman and Diu'), ('27', 'Maharashtra'), ('29', 'Karnataka'),
    ('30', 'Goa'), ('31', 'Lakshadweep'), ('32', 'Kerala'), ('33', 'Tamil Nadu'),
    ('34', 'Puducherry'), ('35', 'Andaman and Nicobar Islands'), ('36', 'Telangana'),
    ('37', 'Andhra Pradesh'), ('38', 'Ladakh'), ('97', 'Other Territory');

-- A company's GST registrations.
CREATE TABLE company_gstins (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    firm_id    bigint      NOT NULL REFERENCES firms (id),
    company_id bigint      NOT NULL REFERENCES companies (id),
    gstin      text        NOT NULL CHECK (gstin ~ '^[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z][1-9A-Z]Z[0-9A-Z]$'),
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (firm_id, gstin)
);
CREATE INDEX company_gstins_company_idx ON company_gstins (company_id);

-- One pull of sales vouchers from Tally for a date range. Each pull is a full snapshot.
CREATE TABLE tally_pulls (
    id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    firm_id       bigint      NOT NULL REFERENCES firms (id),
    company_id    bigint      NOT NULL REFERENCES companies (id),
    from_date     date        NOT NULL,
    to_date       date        NOT NULL CHECK (to_date >= from_date),
    pulled_by     bigint      NOT NULL REFERENCES users (id),
    pulled_at     timestamptz NOT NULL DEFAULT now(),
    voucher_count integer     NOT NULL
);
CREATE INDEX tally_pulls_company_idx ON tally_pulls (company_id, from_date, to_date);

-- A sales voucher as Tally held it at the pull. fy is the financial year, e.g. '2026-27'.
CREATE TABLE vouchers (
    id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    firm_id         bigint  NOT NULL REFERENCES firms (id),
    company_id      bigint  NOT NULL REFERENCES companies (id),
    fy              text    NOT NULL CHECK (fy ~ '^[0-9]{4}-[0-9]{2}$'),
    pull_id         bigint  NOT NULL REFERENCES tally_pulls (id),
    tally_guid      text    NOT NULL,
    voucher_type    text    NOT NULL,
    voucher_number  text    NOT NULL,
    voucher_date    date    NOT NULL,
    party_name      text    NOT NULL,
    party_gstin     text    NOT NULL, -- '' when the customer is unregistered
    place_of_supply text    NOT NULL, -- GST state code; '' when Tally gave none
    UNIQUE (pull_id, tally_guid)
);
CREATE INDEX vouchers_company_fy_idx ON vouchers (company_id, fy);

-- A ledger line of a voucher. Amounts are as Tally signs them (credit positive).
-- kind: sales, igst, cgst, sgst, cess, party or other. rate_bp is a tax ledger's own rate
-- from its master, in basis points (IGST 18% = 1800, CGST 9% = 900); 0 for other lines.
CREATE TABLE voucher_lines (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    voucher_id   bigint NOT NULL REFERENCES vouchers (id),
    ledger_name  text   NOT NULL,
    kind         text   NOT NULL CHECK (kind IN ('sales', 'igst', 'cgst', 'sgst', 'cess', 'party', 'other')),
    rate_bp      integer NOT NULL DEFAULT 0 CHECK (rate_bp >= 0),
    amount_paise bigint NOT NULL
);
CREATE INDEX voucher_lines_voucher_idx ON voucher_lines (voucher_id);

-- A return as filed on the GST portal, uploaded by a user. raw keeps the file as uploaded.
CREATE TABLE filed_returns (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    firm_id     bigint      NOT NULL REFERENCES firms (id),
    company_id  bigint      NOT NULL REFERENCES companies (id),
    gstin       text        NOT NULL,
    form        text        NOT NULL CHECK (form IN ('GSTR-1')),
    period      text        NOT NULL CHECK (period ~ '^[0-9]{4}-[0-9]{2}$'), -- 'YYYY-MM'
    file_sha256 bytea       NOT NULL,
    raw         jsonb       NOT NULL,
    uploaded_by bigint      NOT NULL REFERENCES users (id),
    uploaded_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX filed_returns_company_idx ON filed_returns (company_id, gstin, form, period);

-- One reconciliation of the books against a filed GSTR-1.
CREATE TABLE recon_runs (
    id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    firm_id         bigint      NOT NULL REFERENCES firms (id),
    company_id      bigint      NOT NULL REFERENCES companies (id),
    gstin           text        NOT NULL,
    period          text        NOT NULL CHECK (period ~ '^[0-9]{4}-[0-9]{2}$'),
    pull_id         bigint      NOT NULL REFERENCES tally_pulls (id),
    filed_return_id bigint      NOT NULL REFERENCES filed_returns (id),
    ran_by          bigint      NOT NULL REFERENCES users (id),
    ran_at          timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX recon_runs_company_idx ON recon_runs (company_id, gstin, period);

-- A difference found by a run. Both values are kept with their sources; message says
-- "differs by", never "wrong". books_paise or filed_paise is NULL when that side has nothing.
CREATE TABLE findings (
    id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    firm_id       bigint NOT NULL REFERENCES firms (id),
    run_id        bigint NOT NULL REFERENCES recon_runs (id),
    kind          text   NOT NULL,
    field         text   NOT NULL,
    match_key     text   NOT NULL,
    books_paise   bigint,
    filed_paise   bigint,
    books_source  text   NOT NULL,
    filed_source  text   NOT NULL,
    message       text   NOT NULL
);
CREATE INDEX findings_run_idx ON findings (run_id);

GRANT SELECT ON gst_states TO ca_runtime;
GRANT SELECT, INSERT ON company_gstins TO ca_runtime;
GRANT SELECT, INSERT ON tally_pulls, vouchers, voucher_lines TO ca_runtime;
GRANT SELECT, INSERT ON filed_returns, recon_runs, findings TO ca_runtime;

-- +goose Down
DROP TABLE findings;
DROP TABLE recon_runs;
DROP TABLE filed_returns;
DROP TABLE voucher_lines;
DROP TABLE vouchers;
DROP TABLE tally_pulls;
DROP TABLE company_gstins;
DROP TABLE gst_states;
