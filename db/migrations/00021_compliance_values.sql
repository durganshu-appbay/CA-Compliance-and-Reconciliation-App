-- Compliance values on a settings page. Values (due dates, thresholds, tax, interest and TDS
-- rates, EPF/ESI rates and ceilings, QRMP state groups, form-number start dates) can now be
-- changed by a firm; rule LOGIC still changes only by migration.
--
-- compliance_items   one per value the app uses (e.g. 'threshold.gstr1_b2cl_min', 'due.D03',
--                    'tds.1023.any', 'qrmp.27'), with what a change to it affects.
-- compliance_values  dated versions. firm_id NULL: shipped by a migration (the default for every
--                    firm); otherwise a firm's own value, for that firm only. Rows are never
--                    changed: a correction or a new rate is a new row. amount and params both NULL
--                    means "Not entered". The version in force on a date is the covering row with
--                    the latest effective_from (NULL = from the beginning); on a tie the firm's
--                    own row wins, then the newest row.
-- compliance_confirmations  a CA of a firm confirmed a version, for that firm.
-- recalc_needed      a prepared form or reconciliation run worked out with a value that has
--                    since changed; shown as "prepare again". Never changed silently.
--
-- The old value tables (thresholds, tax_rates, tds_section_rates) are copied here and no longer
-- read by the server. due_date_rules keeps each rule's kind (logic); its params move here.

-- +goose Up
CREATE TABLE compliance_items (
    id          text    PRIMARY KEY CHECK (id ~ '^[a-z0-9_]+(\.[A-Za-z0-9_]+)+$'),
    grp         text    NOT NULL CHECK (grp IN ('due_date', 'threshold', 'interest', 'tds_rate', 'payroll', 'qrmp', 'form_numbers')),
    description text    NOT NULL,
    unit        text    NOT NULL CHECK (unit IN ('paise', 'count', 'bp', 'bp_per_month', 'bp_per_year', 'due_rule', 'day_of_month', 'date')),
    -- What a change affects: 'prepared:<form>' (prepared forms), 'run:<pair>' (reconciliation
    -- runs) are marked for recalculation; 'view:<name>' is worked out again when opened.
    affects     text[]  NOT NULL DEFAULT '{}',
    position    integer NOT NULL DEFAULT 0
);

CREATE TABLE compliance_values (
    id             bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    item_id        text        NOT NULL REFERENCES compliance_items (id),
    firm_id        bigint      REFERENCES firms (id),
    amount         bigint,
    params         jsonb,
    effective_from date,
    effective_to   date,
    source         text        NOT NULL,
    note           text        NOT NULL DEFAULT '',
    added_by       bigint      REFERENCES users (id),
    added_at       timestamptz NOT NULL DEFAULT now(),
    CHECK (amount IS NULL OR params IS NULL),
    CHECK (effective_to IS NULL OR effective_from IS NULL OR effective_to >= effective_from),
    CHECK (firm_id IS NULL OR added_by IS NOT NULL),
    CHECK (firm_id IS NULL OR source <> '')
);
CREATE INDEX compliance_values_item_idx ON compliance_values (item_id, firm_id);

CREATE TABLE compliance_confirmations (
    firm_id      bigint      NOT NULL REFERENCES firms (id),
    value_id     bigint      NOT NULL REFERENCES compliance_values (id),
    confirmed_by bigint      NOT NULL REFERENCES users (id),
    confirmed_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (firm_id, value_id)
);

CREATE TABLE recalc_needed (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    firm_id    bigint      NOT NULL REFERENCES firms (id),
    company_id bigint      NOT NULL REFERENCES companies (id),
    kind       text        NOT NULL CHECK (kind IN ('prepared_form', 'recon_run')),
    ref_id     bigint      NOT NULL,
    value_id   bigint      NOT NULL REFERENCES compliance_values (id),
    marked_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (kind, ref_id, value_id)
);

GRANT SELECT ON compliance_items TO ca_runtime;
GRANT SELECT, INSERT ON compliance_values, compliance_confirmations, recalc_needed TO ca_runtime;

-- Thresholds (Spec 1 rules, GSTR-1, payroll).
INSERT INTO compliance_items (id, grp, description, unit, affects, position)
SELECT 'threshold.' || key,
       CASE WHEN key IN ('eps_wage_ceiling', 'esi_wage_limit') THEN 'payroll' ELSE 'threshold' END,
       description, unit,
       CASE key WHEN 'gstr1_b2cl_min' THEN '{prepared:GSTR1,run:prepared_gstr1}'::text[]
                WHEN 'eps_wage_ceiling' THEN '{view:payroll}'::text[]
                WHEN 'esi_wage_limit' THEN '{view:payroll}'::text[]
                ELSE '{view:forms,view:calendar}'::text[] END,
       row_number() OVER (ORDER BY id)
FROM (SELECT DISTINCT ON (key) key, description, unit, id FROM thresholds ORDER BY key, id) t;
INSERT INTO compliance_values (item_id, amount, effective_from, effective_to, source)
SELECT 'threshold.' || key, value, effective_from, effective_to, source FROM thresholds ORDER BY id;

-- Tax and interest rates.
INSERT INTO compliance_items (id, grp, description, unit, affects, position)
SELECT 'rate.' || key,
       CASE WHEN key LIKE 'ep%' OR key LIKE 'esi%' THEN 'payroll'
            WHEN key = 'tds_no_pan_rate' THEN 'tds_rate' ELSE 'interest' END,
       description, unit,
       CASE WHEN key LIKE 'ep%' OR key LIKE 'esi%' THEN '{view:payroll}'::text[]
            WHEN key = 'tds_no_pan_rate' THEN '{run:tds_rates}'::text[]
            ELSE '{run:liability,view:liability}'::text[] END,
       100 + row_number() OVER (ORDER BY id)
FROM (SELECT DISTINCT ON (key) key, description, unit, id FROM tax_rates ORDER BY key, id) t;
INSERT INTO compliance_values (item_id, amount, effective_from, effective_to, source)
SELECT 'rate.' || key, value, effective_from, effective_to, source FROM tax_rates ORDER BY id;

-- TDS section rates, one item per section code and deductee kind.
INSERT INTO compliance_items (id, grp, description, unit, affects, position)
SELECT DISTINCT ON (r.section_code, r.deductee)
       'tds.' || r.section_code || '.' || r.deductee, 'tds_rate',
       'TDS section ' || r.section_code || ' (' || s.section || '): ' || s.nature ||
           CASE r.deductee WHEN 'any' THEN '' WHEN 'individual_huf' THEN ', individual or HUF' ELSE ', others' END,
       'bp', '{run:tds_rates}', 200 + r.id
FROM tds_section_rates r JOIN tds_sections s ON s.code = r.section_code
ORDER BY r.section_code, r.deductee, r.id;
INSERT INTO compliance_values (item_id, amount, effective_from, effective_to, source)
SELECT 'tds.' || section_code || '.' || deductee, rate_bp, effective_from, effective_to, source
FROM tds_section_rates ORDER BY id;

-- Under the Income-tax Rules 2026 the foreign tax credit statement is Form 44 (rule 76); Form 67
-- is now the adjusted-total-income report (old 29C). Needs CA check.
UPDATE forms SET number_new = 'Form 44', number_old = '67' WHERE code = 'FOREIGN_TAX_CREDIT';

-- Due dates: each rule's parameters (the rule's kind stays in due_date_rules).
INSERT INTO compliance_items (id, grp, description, unit, affects, position)
SELECT 'due.' || r.id, 'due_date', f.number_new ||
           CASE WHEN f.number_old <> '' THEN ' (old ' || f.number_old || ')' ELSE '' END || ': ' || r.description,
       'due_rule',
       CASE WHEN r.form_code IN ('GSTR3B', 'TDS_CHALLAN') AND r.kind = 'month_after'
            THEN '{view:calendar,run:liability,view:liability}'::text[] ELSE '{view:calendar}'::text[] END,
       300 + substr(r.id, 2)::int
FROM due_date_rules r JOIN forms f ON f.code = r.form_code;
INSERT INTO compliance_values (item_id, params, effective_from, effective_to, source)
SELECT 'due.' || id, params, effective_from, effective_to, source FROM due_date_rules ORDER BY id;

-- QRMP: the day of the month after the quarter by which GSTR-3B is filed, per state (rule D04).
INSERT INTO compliance_items (id, grp, description, unit, affects, position)
SELECT 'qrmp.' || code, 'qrmp', 'GSTR-3B under QRMP, ' || name || ' (' || code || '): day of the month after the quarter',
       'day_of_month', '{view:calendar}', 400 + code::int
FROM gst_states;

-- Form numbers: the Income-tax Act 2025's forms (Form 140 and so on) apply from this date.
INSERT INTO compliance_items (id, grp, description, unit, affects, position) VALUES
    ('form_numbers.income_tax_2025_from', 'form_numbers',
     'Income-tax Act 2025 forms (Form 140, 131, 168...): used when the earlier of payment or credit is on or after',
     'date', '{view:tds_statement}', 500);

-- New items.
INSERT INTO compliance_items (id, grp, description, unit, affects, position) VALUES
    ('rate.tds_interest_late_deduction', 'interest', 'TDS: interest on tax not deducted on time, per month or part',
     'bp_per_month', '{view:liability}', 150),
    ('tds_no_pan.1031', 'tds_rate', 'TDS without PAN, section 1031 (purchase of goods): the least rate', 'bp', '{run:tds_rates}', 190),
    ('tds_no_pan.1035', 'tds_rate', 'TDS without PAN, section 1035 (e-commerce participant): the least rate', 'bp', '{run:tds_rates}', 191),
    ('threshold.esi_wage_limit_disability', 'payroll', 'ESI: employees with a disability, with wages up to (not yet used: the salary register has no disability column)',
     'paise', '{view:payroll}', 60);
UPDATE compliance_items SET description = 'EPF, EPS and EDLI: wage ceiling (wages counted up to)' WHERE id = 'threshold.eps_wage_ceiling';

-- Values looked up on 2026-12-30 in official sources, or a copy of one where noted. All needs CA
-- check. A due date with no official source, or no calendar date, stays "Not entered" with what
-- was found in the note.
INSERT INTO compliance_values (item_id, amount, params, effective_from, source, note) VALUES
    -- EPF, EPS and EDLI wage ceiling. September 2026: one ECR, ceiling by calendar days (FAQ Q8, Q9).
    ('threshold.eps_wage_ceiling', 2500000, NULL, '2026-09-17',
     'S.O. 5109(E) dated 17-09-2026 (Code on Social Security 2020, s.2(89)), https://egazette.gov.in/WriteReadData/2026/276299.pdf',
     'EPFO FAQ: applies to EPF, EPS and EDLI; September 2026 split 1-16 at Rs 15,000 and 17-30 at Rs 25,000, https://pmvbry-cdn.epfindia.gov.in/wp-content/uploads/2026/09/EPFO_Wage_Ceiling_FAQs.pdf'),
    ('rate.epf_employee_rate', 1200, NULL, NULL, 'EPFO Wage Ceiling FAQs Q13 (rates unchanged), https://pmvbry-cdn.epfindia.gov.in/wp-content/uploads/2026/09/EPFO_Wage_Ceiling_FAQs.pdf', ''),
    ('rate.eps_rate', 833, NULL, NULL, 'EPFO Wage Ceiling FAQs Q13 (rates unchanged), https://pmvbry-cdn.epfindia.gov.in/wp-content/uploads/2026/09/EPFO_Wage_Ceiling_FAQs.pdf', ''),
    ('threshold.esi_wage_limit', 2100000, NULL, '2026-11-21',
     'Notification dated 20-11-2026 (Code on Social Security 2020, Chapter IV), https://egazette.gov.in/WriteReadData/2026/278112.pdf',
     'S.O. number not read from the PDF; S.O. 6339(E) per a secondary source'),
    ('threshold.esi_wage_limit_disability', 2500000, NULL, '2026-11-21',
     'Notification dated 20-11-2026, https://egazette.gov.in/WriteReadData/2026/278112.pdf', ''),
    ('rate.esi_employee_rate', 75, NULL, '2019-07-01', 'ESIC, https://esic.gov.in/contribution (w.e.f. 01.07.2019)', ''),
    ('rate.esi_employer_rate', 325, NULL, '2019-07-01', 'ESIC, https://esic.gov.in/contribution (w.e.f. 01.07.2019)', ''),
    -- TDS interest and the no-PAN rate, Income-tax Act 2025 (https://egazette.gov.in/WriteReadData/2025/265620.pdf).
    ('rate.tds_interest_late_payment', 150, NULL, '2026-04-01', 'Income-tax Act 2025 s.398(3)(a)(ii)', ''),
    ('rate.tds_interest_late_deduction', 100, NULL, NULL, 'Income-tax Act 1961 s.201(1A)(i), from memory', ''),
    ('rate.tds_interest_late_deduction', 100, NULL, '2026-04-01', 'Income-tax Act 2025 s.398(3)(a)(i)', ''),
    ('rate.tds_no_pan_rate', 2000, NULL, '2026-04-01', 'Income-tax Act 2025 s.397(2)(b)(i)(C)', ''),
    ('tds_no_pan.1031', 500, NULL, '2026-04-01', 'Income-tax Act 2025 s.397(2)(b)(i)(C): 5% for s.393(1) Table Sl. 8(ii)',
     'That code 1031 is Sl. 8(ii) is not confirmed against the Form 140 code list'),
    ('tds_no_pan.1035', 500, NULL, '2026-04-01', 'Income-tax Act 2025 s.397(2)(b)(i)(C): 5% for s.393(1) Table Sl. 8(v)',
     'That code 1035 is Sl. 8(v) is not confirmed against the Form 140 code list'),
    -- TDS section rates, Income-tax Act 2025 s.393(1) Table. Codes to table rows not confirmed.
    ('tds.1023.any', 100, NULL, '2026-04-01', 'Income-tax Act 2025 s.393(1) Table Sl. 6(i), individual or HUF', ''),
    ('tds.1024.any', 200, NULL, '2026-04-01', 'Income-tax Act 2025 s.393(1) Table Sl. 6(i), others', ''),
    ('tds.1026.any', 200, NULL, '2026-04-01', 'Income-tax Act 2025 s.393(1) Table Sl. 6(iii), fees for technical services', ''),
    ('tds.1027.any', 1000, NULL, '2026-04-01', 'Income-tax Act 2025 s.393(1) Table Sl. 6(iii), professional services', ''),
    ('tds.1028.any', 1000, NULL, '2026-04-01', 'Income-tax Act 2025 s.393(1) Table Sl. 6(iii), director', ''),
    ('tds.1006.any', 200, NULL, '2026-04-01', 'Income-tax Act 2025 s.393(1) Table Sl. 1(ii), commission or brokerage', ''),
    ('tds.1008.any', 200, NULL, '2026-04-01', 'Income-tax Act 2025 s.393(1) Table Sl. 2(ii)(a), plant or machinery', ''),
    ('tds.1009.any', 1000, NULL, '2026-04-01', 'Income-tax Act 2025 s.393(1) Table Sl. 2(ii)(b), land or building', ''),
    ('tds.1021.any', 1000, NULL, '2026-04-01', 'Income-tax Act 2025 s.393(1) Table Sl. 5(iii) (rates in force); Finance Bill 2026 First Schedule Part II item 1(a)(i)',
     'Read in the Bill as introduced; the enacted Finance Act 2026 not checked'),
    ('tds.1031.any', 10, NULL, '2026-04-01', 'Income-tax Act 2025 s.393(1) Table Sl. 8(ii), above Rs 50 lakh', ''),
    -- Which Act's forms apply.
    ('form_numbers.income_tax_2025_from', NULL, '{"date": "2026-04-01"}', NULL,
     'Income-tax Act 2025 s.393(1)(c) (credit or payment, whichever is earlier); e-filing TDS Compliance FAQ 1, https://www.incometax.gov.in/iec/foportal/help/all-topics/e-filing-services/%20tds%20compliance-faq', ''),
    -- GST due dates.
    ('due.D04', NULL, '{"state_day": true}', NULL, 'CGST Rules rule 61(1)(ii), Notification 82/2020-CT dated 10-11-2020',
     'The day is per state: see the QRMP values'),
    ('due.D25', NULL, '{"day": 25, "not_quarter_end": true}', NULL, 'CGST Rules rule 61(3), Notification 82/2020-CT dated 10-11-2020',
     'For the first two months of each quarter'),
    ('due.D26', NULL, '{"day": 13}', NULL, 'CGST Act s.39(4), https://cbic-gst.gov.in/pdf/CGST-Act-Updated-31082021.pdf', ''),
    ('due.D27', NULL, NULL, NULL, 'CGST Rules rule 45(3), Notification 35/2021-CT',
     'Not entered: depends on turnover. Above Rs 5 crore: half-yearly, 25 Oct and 25 Apr; otherwise yearly, 25 Apr'),
    ('due.D28', NULL, NULL, NULL, 'CGST Rules rule 96A(1), Notification 37/2017-CT',
     'Not entered: no calendar date; furnished before export, for a financial year'),
    ('due.D29', NULL, NULL, NULL, 'not found in an official source',
     'Secondary sources: G.S.R. 943(E) dated 31-12-2025, every third year by 30 June, from 31-03-2026'),
    ('due.D30', NULL, '{"days": 15}', NULL, 'Companies Act 2013 s.139(1)', ''),
    ('due.D31', NULL, '{"days": 60}', NULL, 'Companies Act 2013 s.92(4)', ''),
    ('due.D32', NULL, '{"days": 60}', NULL, 'Companies Act 2013 s.92(2) and (4): certified with the annual return', ''),
    ('due.D33', NULL, '{"days": 30}', NULL, 'Companies Act 2013 s.137(1)', ''),
    ('due.D34', NULL, '{"days": 30}', NULL, 'Companies Act 2013 s.137(1)', ''),
    ('due.D35', NULL, NULL, NULL, 'Companies (Accounts) Rules rule 12(1B)',
     'Not entered: set year by year (FY 2022-23 by 31-03-2024, G.S.R. 408(E)); none found for FY 2024-25 onwards'),
    ('due.D36', NULL, NULL, NULL, 'not found in an official source',
     'Secondary: within 30 days of the board meeting or 180 days of the year start, whichever is earlier (rule 6(2))'),
    ('due.D37', NULL, NULL, NULL, 'not found in an official source',
     'Secondary: within 30 days of receiving the cost audit report (rule 6(6))'),
    ('due.D38', NULL, '{"dates": ["08-15", "11-15", "02-15", "06-15"], "anchor": "start"}', NULL,
     'Income-tax Rules 2026 rule 215(1) Table Sl. 2 (15 days after the rule 219 statement), G.S.R. 198(E)',
     'Read from a copy of the Gazette'),
    ('due.D39', NULL, NULL, NULL, 'Income-tax Rules 2026 rule 220(4)', 'Not entered: no calendar date; before each remittance'),
    ('due.D40', NULL, '{"dates": ["05-31"], "anchor": "end"}', NULL, 'Income-tax Rules 2026 rule 237(5), G.S.R. 198(E)',
     'Read from a copy of the Gazette'),
    ('due.D41', NULL, '{"dates": ["03-31"], "anchor": "end"}', NULL, 'Income-tax Rules 2026 rule 76(10), G.S.R. 198(E)',
     'Twelve months from the end of the tax year (if the return was on time); read from a copy of the Gazette'),
    ('due.D42', NULL, '{"dates": ["09-30"], "anchor": "end"}', NULL, 'Income-tax Act 2025 s.206(1)(s) and s.63(5)(a)',
     'One month before the return due date (31 October): change it with the return due date'),
    ('due.D43', NULL, NULL, NULL, 'not found', 'Set by each state'),
    ('due.D44', NULL, NULL, NULL, 'not found', 'Set by each state'),
    ('due.D45', NULL, NULL, NULL, 'not found', 'Rules under the labour codes not yet final'),
    ('due.D46', NULL, NULL, NULL, 'not found', 'The POSH Act s.21 sets no central date'),
    ('due.D47', NULL, NULL, NULL, 'not found', 'Rules under the labour codes not yet final');

-- QRMP GSTR-3B: CGST Rules rule 61(1)(ii) (Notification 82/2020-CT). States named by the rule,
-- mapped to GST state codes by this app; 97 (Other Territory) is in neither list.
INSERT INTO compliance_values (item_id, amount, source)
SELECT 'qrmp.' || code, CASE WHEN code IN ('22', '23', '24', '27', '29', '30', '32', '33', '36', '37', '26', '34', '35', '31') THEN 22 ELSE 24 END,
       'CGST Rules rule 61(1)(ii), Notification 82/2020-CT dated 10-11-2020'
FROM gst_states WHERE code <> '97';

REVOKE SELECT ON thresholds, tax_rates, tds_section_rates FROM ca_runtime;

-- Question set v3: v2 plus a company fact payroll needs (section G, Labour).
INSERT INTO question_sets (version, definition)
SELECT 3, jsonb_set(definition, '{sections,6,questions}',
    (definition #> '{sections,6,questions}') ||
    '[{"key": "pf_wages_basis", "type": "single", "text": "Is PF paid on full wages, or on wages up to the wage ceiling?",
       "showIf": "pf_registered == true",
       "options": [{"value": "full", "label": "On full wages"}, {"value": "ceiling", "label": "On wages up to the ceiling"}]}]'::jsonb)
FROM question_sets WHERE version = 2;

-- +goose Down
DELETE FROM company_answers WHERE question_key = 'pf_wages_basis';
DELETE FROM question_sets WHERE version = 3;
UPDATE forms SET number_new = 'Form 67', number_old = '' WHERE code = 'FOREIGN_TAX_CREDIT';
GRANT SELECT ON thresholds, tax_rates, tds_section_rates TO ca_runtime;
DROP TABLE recalc_needed;
DROP TABLE compliance_confirmations;
DROP TABLE compliance_values;
DROP TABLE compliance_items;
