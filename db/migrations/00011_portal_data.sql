-- Spec 2, 4b: what was read from the files downloaded from the GST and income-tax portals and
-- uploaded on the Documents tab (plan 2.1, the "other side"): GSTR-2B (GSTR2B), the filed
-- GSTR-1 JSON and GSTR-3B PDF (GST_FILED), and Form 26AS or Form 168 as text (FORM168_AIS).
--
-- A file is read when it is uploaded, in the same transaction: a file that cannot be read is
-- refused, so nothing is stored for it. Each upload of these documents gets one portal_reads
-- row; a file of a kind the app does not read yet (an AIS, an Excel GSTR-2B) gets one with kind
-- 'not_read'. Rows are never changed: a replaced or removed file keeps its rows, and only the
-- rows of current files (company_documents.removed_at IS NULL) are shown and used.
--
-- Amounts are whole paise. summary holds what the Portal data tab shows (counts and totals in
-- paise), worked out when the file is read.

-- +goose Up

CREATE TABLE portal_reads (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    firm_id     bigint      NOT NULL REFERENCES firms (id),
    company_id  bigint      NOT NULL REFERENCES companies (id),
    document_id bigint      NOT NULL UNIQUE REFERENCES company_documents (id),
    kind        text        NOT NULL CHECK (kind IN ('gstr1', 'gstr3b', 'gstr2b', 'form26as', 'not_read')),
    gstin       text        NOT NULL DEFAULT '',
    pan         text        NOT NULL DEFAULT '',
    period      text        NOT NULL CHECK (period ~ '^[0-9]{4}-[0-9]{2}$'),
    summary     jsonb       NOT NULL DEFAULT '{}',
    read_by     bigint      NOT NULL REFERENCES users (id),
    read_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX portal_reads_company_idx ON portal_reads (company_id, kind, period);

-- One supplier document of a GSTR-2B. part: docdata (the month's documents), docRejdata
-- (rejected on the IMS dashboard) or itcrev (ITC reversal). Columns a section does not have
-- are empty or NULL.
CREATE TABLE gstr2b_documents (
    id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    firm_id         bigint  NOT NULL REFERENCES firms (id),
    read_id         bigint  NOT NULL REFERENCES portal_reads (id),
    part            text    NOT NULL CHECK (part IN ('docdata', 'docRejdata', 'itcrev')),
    section         text    NOT NULL,
    supplier_gstin  text    NOT NULL DEFAULT '',
    supplier_name   text    NOT NULL DEFAULT '',
    supplier_filed  date,
    supplier_period text    NOT NULL DEFAULT '',
    doc_type        text    NOT NULL DEFAULT '',
    supply_type     text    NOT NULL DEFAULT '',
    number          text    NOT NULL CHECK (number <> ''),
    doc_date        date,
    original_type   text    NOT NULL DEFAULT '',
    original_number text    NOT NULL DEFAULT '',
    original_date   date,
    place_of_supply text    NOT NULL DEFAULT '',
    reverse_charge  text    NOT NULL DEFAULT '',
    itc_available   text    NOT NULL DEFAULT '',
    itc_reason      text    NOT NULL DEFAULT '',
    port_code       text    NOT NULL DEFAULT '',
    value_paise     bigint,
    taxable_paise   bigint,
    igst_paise      bigint  NOT NULL,
    cgst_paise      bigint  NOT NULL,
    sgst_paise      bigint  NOT NULL,
    cess_paise      bigint  NOT NULL
);
CREATE INDEX gstr2b_documents_read_idx ON gstr2b_documents (read_id);

-- The ITC summary of a GSTR-2B (itcsumm). section is '' for a group's total.
CREATE TABLE gstr2b_summary (
    firm_id    bigint NOT NULL REFERENCES firms (id),
    read_id    bigint NOT NULL REFERENCES portal_reads (id),
    part       text   NOT NULL,
    grp        text   NOT NULL,
    section    text   NOT NULL,
    igst_paise bigint NOT NULL,
    cgst_paise bigint NOT NULL,
    sgst_paise bigint NOT NULL,
    cess_paise bigint NOT NULL,
    PRIMARY KEY (read_id, part, grp, section)
);

-- One cell of a filed GSTR-3B. paise is NULL when the cell was blank or its row or table was
-- not found: the screen highlights it, nothing is guessed. place is the place of supply, for
-- Table 3.2 only.
CREATE TABLE gstr3b_values (
    firm_id  bigint NOT NULL REFERENCES firms (id),
    read_id  bigint NOT NULL REFERENCES portal_reads (id),
    tbl      text   NOT NULL,
    row_key  text   NOT NULL,
    col      text   NOT NULL,
    place    text   NOT NULL DEFAULT '',
    label    text   NOT NULL DEFAULT '',
    paise    bigint,
    PRIMARY KEY (read_id, tbl, row_key, col, place)
);

-- One entry of Part I (TDS) or Part VI (TCS) of a Form 26AS or Form 168, with its deductor.
CREATE TABLE tds_entries (
    id               bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    firm_id          bigint NOT NULL REFERENCES firms (id),
    read_id          bigint NOT NULL REFERENCES portal_reads (id),
    part             text   NOT NULL CHECK (part IN ('I', 'VI')),
    deductor_name    text   NOT NULL,
    tan              text   NOT NULL CHECK (tan ~ '^[A-Z]{4}[0-9]{5}[A-Z]$'),
    section          text   NOT NULL CHECK (section <> ''),
    transaction_date date   NOT NULL,
    booking_status   text   NOT NULL DEFAULT '',
    booking_date     date,
    remarks          text   NOT NULL DEFAULT '',
    amount_paise     bigint NOT NULL,
    tax_paise        bigint NOT NULL,
    deposited_paise  bigint NOT NULL
);
CREATE INDEX tds_entries_read_idx ON tds_entries (read_id);

-- A filed GSTR-1 now comes from the Documents tab: its row points to the uploaded file, and
-- only rows of current files (or older rows with no file) are used.
ALTER TABLE filed_returns ADD COLUMN document_id bigint UNIQUE REFERENCES company_documents (id);

-- The server only adds rows: what was read is never changed.
GRANT SELECT, INSERT ON portal_reads, gstr2b_documents, gstr2b_summary, gstr3b_values, tds_entries TO ca_runtime;

-- +goose Down
ALTER TABLE filed_returns DROP COLUMN document_id;
DROP TABLE tds_entries;
DROP TABLE gstr3b_values;
DROP TABLE gstr2b_summary;
DROP TABLE gstr2b_documents;
DROP TABLE portal_reads;
