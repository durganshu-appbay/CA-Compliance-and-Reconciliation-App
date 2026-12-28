-- Spec 2, 4a: the books as read from Tally (plan 2.1, 2.2).
--
-- One Tally company is linked to one app company, chosen on the first sync and checked by its
-- Tally GUID on every sync. The books are kept as one current state per company: a voucher
-- that changes or is deleted in Tally is updated here, and its previous version is kept in
-- book_voucher_versions, which is never changed. Each sync is recorded in tally_syncs.
--
-- Amounts are whole paise, signed as Tally signs them: debit negative, credit positive.
-- Step 2's tally_pulls, vouchers and voucher_lines stay as they were; GSTR-1 reads these instead.

-- +goose Up

CREATE TABLE tally_links (
    company_id  bigint      PRIMARY KEY REFERENCES companies (id),
    firm_id     bigint      NOT NULL REFERENCES firms (id),
    tally_guid  text        NOT NULL CHECK (tally_guid <> ''),
    tally_name  text        NOT NULL CHECK (tally_name <> ''),
    books_from  date        NOT NULL,
    linked_by   bigint      NOT NULL REFERENCES users (id),
    linked_at   timestamptz NOT NULL DEFAULT now(),
    UNIQUE (firm_id, tally_guid)
);

-- One sync, recorded when it ends. kind: full (every voucher of the financial year) or changes
-- (vouchers altered since the last sync's mark, and a check for deleted ones). alter_mark is
-- Tally's highest voucher alteration number when the sync began. started_by is NULL for a
-- scheduled sync. A failed sync is recorded too, with its error and no counts.
CREATE TABLE tally_syncs (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    firm_id     bigint      NOT NULL REFERENCES firms (id),
    company_id  bigint      NOT NULL REFERENCES companies (id),
    fy          text        NOT NULL CHECK (fy ~ '^[0-9]{4}-[0-9]{2}$'),
    kind        text        NOT NULL CHECK (kind IN ('full', 'changes')),
    status      text        NOT NULL CHECK (status IN ('ok', 'failed')),
    error       text        NOT NULL DEFAULT '',
    alter_mark  bigint      NOT NULL DEFAULT 0,
    added       integer     NOT NULL DEFAULT 0,
    changed     integer     NOT NULL DEFAULT 0,
    deleted     integer     NOT NULL DEFAULT 0,
    started_by  bigint      REFERENCES users (id),
    started_at  timestamptz NOT NULL,
    finished_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX tally_syncs_company_idx ON tally_syncs (company_id, fy, finished_at);

-- Masters, as Tally holds them now. parent is '' under Tally's Primary. deleted_at is set when
-- a master is no longer in Tally.
CREATE TABLE tally_groups (
    id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    firm_id       bigint  NOT NULL REFERENCES firms (id),
    company_id    bigint  NOT NULL REFERENCES companies (id),
    guid          text    NOT NULL,
    name          text    NOT NULL,
    parent        text    NOT NULL,
    primary_group text    NOT NULL,
    is_revenue    boolean NOT NULL,
    alter_id      bigint  NOT NULL,
    deleted_at    timestamptz,
    UNIQUE (company_id, guid)
);

CREATE TABLE tally_ledgers (
    id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    firm_id       bigint  NOT NULL REFERENCES firms (id),
    company_id    bigint  NOT NULL REFERENCES companies (id),
    guid          text    NOT NULL,
    name          text    NOT NULL,
    parent        text    NOT NULL,
    primary_group text    NOT NULL,
    opening_paise bigint  NOT NULL, -- at the start of the books (Tally's books-from date)
    pan           text    NOT NULL,
    gstin         text    NOT NULL, -- the latest registration; '' when none
    gst_reg_type  text    NOT NULL,
    state         text    NOT NULL,
    tax_type      text    NOT NULL, -- for Duties & Taxes ledgers: GST, TDS, TCS, Others
    gst_duty_head text    NOT NULL, -- IGST, CGST, SGST/UTGST, Cess
    bill_wise     boolean NOT NULL,
    alter_id      bigint  NOT NULL,
    deleted_at    timestamptz,
    UNIQUE (company_id, guid)
);
CREATE INDEX tally_ledgers_name_idx ON tally_ledgers (company_id, name);

CREATE TABLE tally_stock_items (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    firm_id    bigint NOT NULL REFERENCES firms (id),
    company_id bigint NOT NULL REFERENCES companies (id),
    guid       text   NOT NULL,
    name       text   NOT NULL,
    parent     text   NOT NULL,
    unit       text   NOT NULL,
    alter_id   bigint NOT NULL,
    deleted_at timestamptz,
    UNIQUE (company_id, guid)
);
CREATE INDEX tally_stock_items_name_idx ON tally_stock_items (company_id, name);

-- GST details of a ledger or stock item, as dated in its master. Rates are basis points
-- (18% = 1800). Replaced each time the master is stored.
CREATE TABLE tally_gst_rates (
    id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    firm_id         bigint NOT NULL REFERENCES firms (id),
    company_id      bigint NOT NULL REFERENCES companies (id),
    master_guid     text   NOT NULL,
    applicable_from date   NOT NULL,
    taxability      text   NOT NULL,
    hsn             text   NOT NULL,
    igst_bp         integer NOT NULL CHECK (igst_bp >= 0),
    cgst_bp         integer NOT NULL CHECK (cgst_bp >= 0),
    sgst_bp         integer NOT NULL CHECK (sgst_bp >= 0)
);
CREATE INDEX tally_gst_rates_master_idx ON tally_gst_rates (company_id, master_guid);

-- Vouchers, current state. base_type is the built-in type a custom voucher type belongs to
-- (Sales, Purchase, Payment, Receipt, Journal, Contra, Credit Note, Debit Note, ...).
-- place_of_supply is the GST state code; '' when Tally gave no state the app knows.
CREATE TABLE book_vouchers (
    id                   bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    firm_id              bigint  NOT NULL REFERENCES firms (id),
    company_id           bigint  NOT NULL REFERENCES companies (id),
    fy                   text    NOT NULL CHECK (fy ~ '^[0-9]{4}-[0-9]{2}$'),
    guid                 text    NOT NULL,
    master_id            bigint  NOT NULL,
    alter_id             bigint  NOT NULL,
    voucher_type         text    NOT NULL,
    base_type            text    NOT NULL,
    voucher_number       text    NOT NULL,
    voucher_date         date    NOT NULL,
    reference            text    NOT NULL,
    reference_date       date,
    party_name           text    NOT NULL,
    party_gstin          text    NOT NULL,
    place_of_supply      text    NOT NULL,
    place_of_supply_name text    NOT NULL,
    narration            text    NOT NULL,
    cancelled            boolean NOT NULL,
    optional             boolean NOT NULL,
    deleted_at           timestamptz,
    sync_id              bigint  NOT NULL REFERENCES tally_syncs (id),
    UNIQUE (company_id, guid)
);
CREATE INDEX book_vouchers_period_idx ON book_vouchers (company_id, fy, voucher_date) WHERE deleted_at IS NULL;

CREATE TABLE book_lines (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    voucher_id   bigint  NOT NULL REFERENCES book_vouchers (id) ON DELETE CASCADE,
    position     integer NOT NULL,
    ledger_name  text    NOT NULL,
    amount_paise bigint  NOT NULL,
    UNIQUE (voucher_id, position)
);

-- Bill references of a line (by its position): New Ref, Agst Ref, Advance or On Account.
CREATE TABLE book_bill_refs (
    id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    voucher_id    bigint  NOT NULL REFERENCES book_vouchers (id) ON DELETE CASCADE,
    line_position integer NOT NULL,
    bill_name     text    NOT NULL,
    bill_type     text    NOT NULL,
    credit_period text    NOT NULL,
    amount_paise  bigint  NOT NULL,
    FOREIGN KEY (voucher_id, line_position) REFERENCES book_lines (voucher_id, position) ON DELETE CASCADE
);
CREATE INDEX book_bill_refs_voucher_idx ON book_bill_refs (voucher_id);

-- Stock lines. Quantity and rate are kept as Tally wrote them (" 20 Nos", "900.00/Nos").
CREATE TABLE book_items (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    voucher_id   bigint  NOT NULL REFERENCES book_vouchers (id) ON DELETE CASCADE,
    position     integer NOT NULL,
    item_name    text    NOT NULL,
    quantity     text    NOT NULL,
    rate         text    NOT NULL,
    amount_paise bigint  NOT NULL,
    ledger_name  text    NOT NULL,
    UNIQUE (voucher_id, position)
);

-- A voucher as it was before a sync changed or deleted it. Never changed.
CREATE TABLE book_voucher_versions (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    firm_id     bigint      NOT NULL REFERENCES firms (id),
    voucher_id  bigint      NOT NULL REFERENCES book_vouchers (id),
    alter_id    bigint      NOT NULL,
    reason      text        NOT NULL CHECK (reason IN ('changed', 'deleted')),
    data        jsonb       NOT NULL,
    sync_id     bigint      NOT NULL REFERENCES tally_syncs (id),
    replaced_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX book_voucher_versions_voucher_idx ON book_voucher_versions (voucher_id);

-- Ledger mapping (plan 2.1). A ledger's standard category comes from a rule on Tally's own
-- group, tax type and GST duty head, or from a person who confirmed it. Rules are data:
-- "needs CA check". A NULL in a rule matches anything; the most specific matching rule wins.
CREATE TABLE ledger_categories (
    code  text PRIMARY KEY,
    label text NOT NULL
);
INSERT INTO ledger_categories (code, label) VALUES
    ('sales', 'Sales'), ('purchase', 'Purchases'),
    ('direct_income', 'Direct income'), ('indirect_income', 'Indirect income'),
    ('direct_expense', 'Direct expense'), ('indirect_expense', 'Indirect expense'),
    ('gst_igst', 'GST: IGST'), ('gst_cgst', 'GST: CGST'), ('gst_sgst', 'GST: SGST/UTGST'),
    ('gst_cess', 'GST: cess'), ('tds', 'TDS'), ('tcs', 'TCS'), ('other_tax', 'Other duty or tax'),
    ('bank', 'Bank'), ('bank_od', 'Bank overdraft'), ('cash', 'Cash'),
    ('debtor', 'Customer (debtor)'), ('creditor', 'Supplier (creditor)'),
    ('capital', 'Capital'), ('reserves', 'Reserves and surplus'), ('loan', 'Loan (liability)'),
    ('fixed_asset', 'Fixed asset'), ('investment', 'Investment'),
    ('current_asset', 'Other current asset'), ('current_liability', 'Other current liability'),
    ('suspense', 'Suspense'), ('branch', 'Branch or division'), ('misc_asset', 'Misc. expenses (asset)'),
    ('profit_loss', 'Profit and loss account');

CREATE TABLE ledger_category_rules (
    id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    primary_group text NOT NULL,
    tax_type      text,
    gst_duty_head text,
    category      text NOT NULL REFERENCES ledger_categories (code),
    UNIQUE NULLS NOT DISTINCT (primary_group, tax_type, gst_duty_head)
);
INSERT INTO ledger_category_rules (primary_group, tax_type, gst_duty_head, category) VALUES
    ('Sales Accounts', NULL, NULL, 'sales'),
    ('Purchase Accounts', NULL, NULL, 'purchase'),
    ('Direct Incomes', NULL, NULL, 'direct_income'),
    ('Indirect Incomes', NULL, NULL, 'indirect_income'),
    ('Direct Expenses', NULL, NULL, 'direct_expense'),
    ('Indirect Expenses', NULL, NULL, 'indirect_expense'),
    ('Duties & Taxes', 'GST', 'IGST', 'gst_igst'),
    ('Duties & Taxes', 'GST', 'CGST', 'gst_cgst'),
    ('Duties & Taxes', 'GST', 'SGST/UTGST', 'gst_sgst'),
    ('Duties & Taxes', 'GST', 'Cess', 'gst_cess'),
    ('Duties & Taxes', 'TDS', NULL, 'tds'),
    ('Duties & Taxes', 'TCS', NULL, 'tcs'),
    ('Bank Accounts', NULL, NULL, 'bank'),
    ('Bank OD A/c', NULL, NULL, 'bank_od'),
    ('Cash-in-Hand', NULL, NULL, 'cash'),
    ('Sundry Debtors', NULL, NULL, 'debtor'),
    ('Sundry Creditors', NULL, NULL, 'creditor'),
    ('Capital Account', NULL, NULL, 'capital'),
    ('Reserves & Surplus', NULL, NULL, 'reserves'),
    ('Loans (Liability)', NULL, NULL, 'loan'),
    ('Secured Loans', NULL, NULL, 'loan'),
    ('Unsecured Loans', NULL, NULL, 'loan'),
    ('Fixed Assets', NULL, NULL, 'fixed_asset'),
    ('Investments', NULL, NULL, 'investment'),
    ('Current Assets', NULL, NULL, 'current_asset'),
    ('Deposits (Asset)', NULL, NULL, 'current_asset'),
    ('Loans & Advances (Asset)', NULL, NULL, 'current_asset'),
    ('Stock-in-Hand', NULL, NULL, 'current_asset'),
    ('Current Liabilities', NULL, NULL, 'current_liability'),
    ('Provisions', NULL, NULL, 'current_liability'),
    ('Suspense A/c', NULL, NULL, 'suspense'),
    ('Branch / Divisions', NULL, NULL, 'branch'),
    ('Misc. Expenses (ASSET)', NULL, NULL, 'misc_asset'),
    ('', NULL, NULL, 'profit_loss'); -- Tally's Profit & Loss A/c sits under Primary

-- A person's confirmed category for a ledger; it takes precedence over the rules.
CREATE TABLE ledger_category_choices (
    company_id   bigint      NOT NULL REFERENCES companies (id),
    firm_id      bigint      NOT NULL REFERENCES firms (id),
    ledger_guid  text        NOT NULL,
    category     text        NOT NULL REFERENCES ledger_categories (code),
    confirmed_by bigint      NOT NULL REFERENCES users (id),
    confirmed_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (company_id, ledger_guid)
);

-- GSTR-1 runs now read the books of a sync; pull_id stays for runs made before.
ALTER TABLE recon_runs ALTER COLUMN pull_id DROP NOT NULL;
ALTER TABLE recon_runs ADD COLUMN sync_id bigint REFERENCES tally_syncs (id);
ALTER TABLE recon_runs ADD CHECK ((pull_id IS NULL) <> (sync_id IS NULL));

GRANT SELECT, INSERT ON tally_links, tally_syncs, book_voucher_versions TO ca_runtime;
GRANT UPDATE (tally_name, books_from) ON tally_links TO ca_runtime;
GRANT SELECT, INSERT, UPDATE ON tally_groups, tally_ledgers, tally_stock_items, book_vouchers TO ca_runtime;
GRANT SELECT, INSERT, DELETE ON tally_gst_rates, book_lines, book_bill_refs, book_items TO ca_runtime;
GRANT SELECT ON ledger_categories, ledger_category_rules TO ca_runtime;
GRANT SELECT, INSERT, UPDATE ON ledger_category_choices TO ca_runtime;

-- +goose Down
DELETE FROM findings WHERE run_id IN (SELECT id FROM recon_runs WHERE pull_id IS NULL);
DELETE FROM recon_runs WHERE pull_id IS NULL;
ALTER TABLE recon_runs DROP COLUMN sync_id;
ALTER TABLE recon_runs ALTER COLUMN pull_id SET NOT NULL;
DROP TABLE ledger_category_choices;
DROP TABLE ledger_category_rules;
DROP TABLE ledger_categories;
DROP TABLE book_voucher_versions;
DROP TABLE book_items;
DROP TABLE book_bill_refs;
DROP TABLE book_lines;
DROP TABLE book_vouchers;
DROP TABLE tally_gst_rates;
DROP TABLE tally_stock_items;
DROP TABLE tally_ledgers;
DROP TABLE tally_groups;
DROP TABLE tally_syncs;
DROP TABLE tally_links;
