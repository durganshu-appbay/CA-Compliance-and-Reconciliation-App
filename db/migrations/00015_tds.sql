-- Spec 2, 4f: TDS (plan 2.3, 2.6). The quarterly TDS statement Form 140 (old 26Q, Income-tax Act
-- 2025, tax year 2026-27 onwards) prepared from the books, the TDS rate check, and Form 168
-- against the books' TDS receivable.
--
-- tds_state_codes and tds_sections come from Protean's "File Format for Non-Salary TDS File -
-- Form Number 140 (26Q) - Q1 to Q4 (Version 1.1)", Annexures 1 and 2 (22-07-2026).
-- tds_section_rates were entered from memory on 2026-12-29, as the developer agreed: every row
-- "needs CA check", and a section without a rate here is not checked.

-- +goose Up
CREATE TABLE tds_state_codes (
    code     text PRIMARY KEY,                       -- Form 140 state code (Annexure 1)
    name     text NOT NULL,
    gst_code text REFERENCES gst_states (code) UNIQUE -- the same state's GST code
);
INSERT INTO tds_state_codes (code, name, gst_code) VALUES
    ('01', 'ANDAMAN AND NICOBAR ISLANDS', '35'), ('02', 'ANDHRA PRADESH', '37'), ('03', 'ARUNACHAL PRADESH', '12'),
    ('04', 'ASSAM', '18'), ('05', 'BIHAR', '10'), ('06', 'CHANDIGARH', '04'),
    ('07', 'DADRA & NAGAR HAVELI AND DAMAN & DIU', '26'), ('09', 'DELHI', '07'), ('10', 'GOA', '30'),
    ('11', 'GUJARAT', '24'), ('12', 'HARYANA', '06'), ('13', 'HIMACHAL PRADESH', '02'), ('14', 'JAMMU & KASHMIR', '01'),
    ('15', 'KARNATAKA', '29'), ('16', 'KERALA', '32'), ('17', 'LAKSHWADEEP', '31'), ('18', 'MADHYA PRADESH', '23'),
    ('19', 'MAHARASHTRA', '27'), ('20', 'MANIPUR', '14'), ('21', 'MEGHALAYA', '17'), ('22', 'MIZORAM', '15'),
    ('23', 'NAGALAND', '13'), ('24', 'ODISHA', '21'), ('25', 'PONDICHERRY', '34'), ('26', 'PUNJAB', '03'),
    ('27', 'RAJASTHAN', '08'), ('28', 'SIKKIM', '11'), ('29', 'TAMIL NADU', '33'), ('30', 'TRIPURA', '16'),
    ('31', 'UTTAR PRADESH', '09'), ('32', 'WEST BENGAL', '19'), ('33', 'CHHATTISGARH', '22'), ('34', 'UTTARAKHAND', '05'),
    ('35', 'JHARKHAND', '20'), ('36', 'TELANGANA', '36'), ('37', 'LADAKH', '38');

CREATE TABLE tds_sections (
    code    text PRIMARY KEY,  -- the four-digit section code of Form 140
    section text NOT NULL,     -- the Income-tax Act 2025 section
    nature  text NOT NULL
);
INSERT INTO tds_sections (code, section, nature) VALUES
    ('1004', '392(7)', 'Payment of accumulated balance due to an employee'),
    ('1005', '393(1) Table 1(i)', 'Commission or brokerage: insurance'),
    ('1006', '393(1) Table 1(ii)', 'Commission or brokerage: others'),
    ('1008', '393(1) Table 2(ii).D(a)', 'Rent on machinery, plant or equipment'),
    ('1009', '393(1) Table 2(ii).D(b)', 'Rent other than machinery (land, building, furniture)'),
    ('1011', '393(1) Table 3(ii)', 'Consideration under a joint development agreement'),
    ('1012', '393(1) Table 3(iii)', 'Compensation on acquisition of immovable property'),
    ('1013', '393(1) Table 4(i)', 'Income from units of mutual funds'),
    ('1014', '393(1) Table 4(ii)', 'Interest from units of a business trust'),
    ('1015', '393(1) Table 4(ii)', 'Dividend from units of a business trust'),
    ('1016', '393(1) Table 4(ii)', 'Rent from units of a real estate investment trust'),
    ('1017', '393(1) Table 4(iii)', 'Income from units of an investment fund'),
    ('1018', '393(1) Table 4(iv)', 'Income from investment in a securitisation trust'),
    ('1019', '393(1) Table 5(i)', 'Interest on securities'),
    ('1020', '393(1) Table 5(ii).D(a)', 'Interest other than on securities: senior citizen'),
    ('1021', '393(1) Table 5(ii).D(b)', 'Interest other than on securities: others'),
    ('1022', '393(1) Table 5(iii)', 'Interest other than on securities'),
    ('1023', '393(1) Table 6(i).D(a)', 'Work contract: contractor an individual or HUF'),
    ('1024', '393(1) Table 6(i).D(b)', 'Work contract: contractor other than an individual or HUF'),
    ('1026', '393(1) Table 6(iii).D(a)', 'Fees for technical services, royalty'),
    ('1027', '393(1) Table 6(iii).D(b)', 'Fees for professional services'),
    ('1028', '393(1) Table 6(iii).D(b)', 'Remuneration, fees or commission to a director'),
    ('1029', '393(1) Table 7', 'Dividends'),
    ('1030', '393(1) Table 8(i)', 'Sum under a life insurance policy'),
    ('1031', '393(1) Table 8(ii)', 'Purchase of goods'),
    ('1033', '393(1) Table 8(iv)', 'Benefit or perquisite of business or profession'),
    ('1035', '393(1) Table 8(v)', 'E-commerce participant sales'),
    ('1037', '393(1) Table 8(vi)', 'Transfer of a virtual digital asset'),
    ('1058', '393(3) Table 1', 'Winnings from lottery, crossword puzzle, card game'),
    ('1060', '393(3) Table 2', 'Winnings from online games'),
    ('1062', '393(3) Table 3', 'Winnings from horse races'),
    ('1063', '393(3) Table 4', 'Commission on lottery tickets'),
    ('1067', '393(3) Table 7', 'Salary, remuneration, commission, bonus or interest to a partner');

-- deductee: individual_huf (PAN's 4th letter P or H), other, or any. [ASSUMPTION] from memory.
CREATE TABLE tds_section_rates (
    id             bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    section_code   text    NOT NULL REFERENCES tds_sections (code),
    deductee       text    NOT NULL CHECK (deductee IN ('individual_huf', 'other', 'any')),
    rate_bp        bigint  NOT NULL CHECK (rate_bp >= 0), -- basis points of the amount: 1% = 100
    effective_from date,
    effective_to   date,
    source         text    NOT NULL,
    ca_checked     boolean NOT NULL DEFAULT false
);
INSERT INTO tds_section_rates (section_code, deductee, rate_bp, source) VALUES
    ('1023', 'any', 100, 'From memory (old 194C, individual or HUF 1%); needs CA check'),
    ('1024', 'any', 200, 'From memory (old 194C, others 2%); needs CA check'),
    ('1026', 'any', 200, 'From memory (old 194J technical services 2%); needs CA check'),
    ('1027', 'any', 1000, 'From memory (old 194J professional 10%); needs CA check'),
    ('1028', 'any', 1000, 'From memory (old 194J director 10%); needs CA check'),
    ('1006', 'any', 200, 'From memory (old 194H 2%); needs CA check'),
    ('1008', 'any', 200, 'From memory (old 194I machinery 2%); needs CA check'),
    ('1009', 'any', 1000, 'From memory (old 194I land or building 10%); needs CA check'),
    ('1021', 'any', 1000, 'From memory (old 194A 10%); needs CA check'),
    ('1031', 'any', 10, 'From memory (old 194Q 0.1%); needs CA check');

-- Without the deductee's PAN, tax is deducted at a higher rate. [ASSUMPTION] from memory.
INSERT INTO tax_rates (key, description, unit, value, source) VALUES
    ('tds_no_pan_rate', 'TDS: the least rate when the deductee has no PAN', 'bp', 2000,
        'Income-tax Act 1961 section 206AA (20%), from memory; the 2025 Act section not confirmed; needs CA check');

-- Each TDS ledger's section code, chosen by a person (Tally's ledger names use the old sections).
CREATE TABLE tds_ledger_sections (
    company_id   bigint      NOT NULL REFERENCES companies (id),
    firm_id      bigint      NOT NULL REFERENCES firms (id),
    ledger_guid  text        NOT NULL,
    section_code text        NOT NULL REFERENCES tds_sections (code),
    chosen_by    bigint      NOT NULL REFERENCES users (id),
    chosen_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (company_id, ledger_guid)
);

-- What Tally does not hold about a TDS payment: the challan's BSR code and serial number, and the
-- interest, fee and other amounts in it. One row per payment voucher (by its Tally GUID).
CREATE TABLE tds_challans (
    company_id     bigint      NOT NULL REFERENCES companies (id),
    firm_id        bigint      NOT NULL REFERENCES firms (id),
    voucher_guid   text        NOT NULL,
    bsr_code       text        NOT NULL CHECK (bsr_code ~ '^[0-9]{7}$'),
    challan_serial text        NOT NULL CHECK (challan_serial ~ '^[0-9]{1,5}$'),
    interest_paise bigint      NOT NULL DEFAULT 0 CHECK (interest_paise >= 0),
    fee_paise      bigint      NOT NULL DEFAULT 0 CHECK (fee_paise >= 0),
    others_paise   bigint      NOT NULL DEFAULT 0 CHECK (others_paise >= 0),
    entered_by     bigint      NOT NULL REFERENCES users (id),
    entered_at     timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (company_id, voucher_guid)
);

-- The deductor and the person responsible, as Form 140's batch header needs them. Prefilled from
-- the company's details on the screen; '' is not entered (the file waits for it).
CREATE TABLE tds_deductor_details (
    company_id        bigint      PRIMARY KEY REFERENCES companies (id),
    firm_id           bigint      NOT NULL REFERENCES firms (id),
    deductor_type     text        NOT NULL DEFAULT '',
    address1          text        NOT NULL DEFAULT '',
    address2          text        NOT NULL DEFAULT '',
    address3          text        NOT NULL DEFAULT '',
    address4          text        NOT NULL DEFAULT '',
    address5          text        NOT NULL DEFAULT '',
    state_code        text        NOT NULL DEFAULT '',
    pincode           text        NOT NULL DEFAULT '',
    email             text        NOT NULL DEFAULT '',
    phone             text        NOT NULL DEFAULT '',
    resp_name         text        NOT NULL DEFAULT '',
    resp_designation  text        NOT NULL DEFAULT '',
    resp_pan          text        NOT NULL DEFAULT '',
    resp_address1     text        NOT NULL DEFAULT '',
    resp_state_code   text        NOT NULL DEFAULT '',
    resp_pincode      text        NOT NULL DEFAULT '',
    resp_email        text        NOT NULL DEFAULT '',
    resp_phone        text        NOT NULL DEFAULT '',
    updated_by        bigint      NOT NULL REFERENCES users (id),
    updated_at        timestamptz NOT NULL DEFAULT now()
);

-- A ledger category for TDS deducted by customers (an asset), matched to Form 168.
INSERT INTO ledger_categories (code, label) VALUES ('tds_receivable', 'TDS receivable (deducted by customers)');

ALTER TABLE recon_runs DROP CONSTRAINT recon_runs_pair_check;
ALTER TABLE recon_runs ADD CONSTRAINT recon_runs_pair_check
    CHECK (pair IN ('gstr1', 'gstr2b', 'gstr3b', 'prepared_gstr1', 'prepared_gstr3b', 'liability', 'tds_rates', 'form168'));
INSERT INTO form_dependencies (form, depends_on, reason) VALUES
    ('FORM140', 'TDS_RATES', 'the quarterly statement reports the tax deducted at these rates'),
    ('ITR6', 'FORM168', 'the return claims the TDS credit shown in Form 168');

GRANT SELECT ON tds_state_codes, tds_sections, tds_section_rates TO ca_runtime;
GRANT SELECT, INSERT, UPDATE ON tds_ledger_sections, tds_challans, tds_deductor_details TO ca_runtime;

-- +goose Down
DELETE FROM form_dependencies WHERE depends_on IN ('TDS_RATES', 'FORM168');
DELETE FROM findings WHERE run_id IN (SELECT id FROM recon_runs WHERE pair IN ('tds_rates', 'form168'));
DELETE FROM recon_runs WHERE pair IN ('tds_rates', 'form168');
ALTER TABLE recon_runs DROP CONSTRAINT recon_runs_pair_check;
ALTER TABLE recon_runs ADD CONSTRAINT recon_runs_pair_check
    CHECK (pair IN ('gstr1', 'gstr2b', 'gstr3b', 'prepared_gstr1', 'prepared_gstr3b', 'liability'));
DELETE FROM ledger_category_choices WHERE category = 'tds_receivable';
DELETE FROM ledger_categories WHERE code = 'tds_receivable';
DROP TABLE tds_deductor_details;
DROP TABLE tds_challans;
DROP TABLE tds_ledger_sections;
DELETE FROM tax_rates WHERE key = 'tds_no_pan_rate';
DROP TABLE tds_section_rates;
DROP TABLE tds_sections;
DROP TABLE tds_state_codes;
