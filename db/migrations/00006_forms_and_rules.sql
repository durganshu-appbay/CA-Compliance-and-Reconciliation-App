-- Spec 1, 1.4: which forms apply. Forms, thresholds and rules are data (CLAUDE.md rule 6).
-- Every rule and threshold starts with ca_checked = false: "needs CA check" until a CA confirms.
--
-- A rule is an expr-lang/expr condition over the onboarding answers (by question key), the
-- derived fact any_gstin_qrmp (from the company details), and thresholds as t_<key>. A
-- threshold stored without a value makes its rules "cannot decide: value not yet entered".

-- +goose Up

-- Question set v2: v1 plus "Does it pay MAT?" in section E, which rule R26 (Form 66) needs and
-- plan 1.3 does not ask.
INSERT INTO question_sets (version, definition)
SELECT 2, jsonb_set(definition, '{sections,4,questions}',
    (definition #> '{sections,4,questions}') ||
    '[{"key": "pays_mat", "type": "yes_no", "text": "Does it pay Minimum Alternate Tax (MAT)?"}]'::jsonb)
FROM question_sets WHERE version = 1;

CREATE TABLE forms (
    code       text PRIMARY KEY,
    name       text NOT NULL,
    authority  text NOT NULL CHECK (authority IN ('gst', 'income_tax', 'mca', 'labour', 'rbi')),
    number_new text NOT NULL,  -- the form number to show, e.g. 'Form 140', 'GSTR-1'
    number_old text NOT NULL DEFAULT '' -- the old income-tax number, e.g. '26Q'; '' if none
);

CREATE TABLE thresholds (
    id             bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    key            text    NOT NULL CHECK (key ~ '^[a-z0-9_]+$'),
    description    text    NOT NULL,
    unit           text    NOT NULL CHECK (unit IN ('paise', 'count')),
    value          bigint, -- NULL: not yet entered
    effective_from date,   -- NULL: no known start
    effective_to   date,
    source         text    NOT NULL,
    ca_checked     boolean NOT NULL DEFAULT false
);
CREATE UNIQUE INDEX thresholds_key_from_idx ON thresholds (key, coalesce(effective_from, '-infinity'::date));

CREATE TABLE applicability_rules (
    id             text    PRIMARY KEY,
    description    text    NOT NULL,      -- the row of plan 1.4, in words
    condition      text    NOT NULL,      -- expr-lang/expr, true when the forms apply
    forms          text[]  NOT NULL,
    effective_from date,
    effective_to   date,
    ca_checked     boolean NOT NULL DEFAULT false
);

GRANT SELECT ON forms, thresholds, applicability_rules TO ca_runtime;

INSERT INTO forms (code, name, authority, number_new, number_old) VALUES
    ('ITR6', 'Income-tax return of a company', 'income_tax', 'ITR-6', ''),
    ('ADVANCE_TAX', 'Advance tax', 'income_tax', 'Advance tax', ''),
    ('TDS_CHALLAN', 'TDS/TCS payment challan', 'income_tax', 'TDS challan', ''),
    ('TDS_SALARY', 'TDS return: salaries', 'income_tax', 'Form 138', '24Q'),
    ('TDS_SALARY_CERT', 'TDS certificate: salaries', 'income_tax', 'Form 130', '16'),
    ('TDS_RESIDENT', 'TDS return: payments to residents', 'income_tax', 'Form 140', '26Q'),
    ('TDS_RESIDENT_CERT', 'TDS certificate: payments to residents', 'income_tax', 'Form 131', '16A'),
    ('TDS_NONRESIDENT', 'TDS return: payments to non-residents', 'income_tax', 'Form 144', '27Q'),
    ('NONRESIDENT_REMIT', 'Remittance to non-residents: declaration and certificate', 'income_tax', 'Form 145/146', '15CA/CB'),
    ('TCS', 'TCS return', 'income_tax', 'Form 143', '27EQ'),
    ('TAX_AUDIT', 'Tax audit report', 'income_tax', 'Form 26', '3CA/3CB/3CD'),
    ('TP_REPORT', 'Transfer pricing report', 'income_tax', 'Form 48', '3CEB'),
    ('MAT_REPORT', 'MAT report', 'income_tax', 'Form 66', '29B'),
    ('SFT', 'Statement of financial transactions', 'income_tax', 'Form 165', '61A'),
    ('FOREIGN_TAX_CREDIT', 'Foreign tax credit statement', 'income_tax', 'Form 67', ''),
    ('AOC4', 'Financial statements', 'mca', 'AOC-4', ''),
    ('AOC4_XBRL', 'Financial statements in XBRL', 'mca', 'AOC-4 XBRL', ''),
    ('AOC4_CFS', 'Consolidated financial statements', 'mca', 'AOC-4 CFS', ''),
    ('MGT7', 'Annual return', 'mca', 'MGT-7', ''),
    ('MGT7A', 'Annual return of a small company or OPC', 'mca', 'MGT-7A', ''),
    ('MGT8', 'Certification of the annual return', 'mca', 'MGT-8', ''),
    ('ADT1', 'Appointment of auditor', 'mca', 'ADT-1', ''),
    ('DIR3KYC', 'Director KYC', 'mca', 'DIR-3 KYC', ''),
    ('DPT3', 'Return of deposits', 'mca', 'DPT-3', ''),
    ('CSR2', 'CSR report', 'mca', 'CSR-2', ''),
    ('CRA2', 'Appointment of cost auditor', 'mca', 'CRA-2', ''),
    ('CRA4', 'Cost audit report', 'mca', 'CRA-4', ''),
    ('MSME1', 'Dues to micro and small enterprises', 'mca', 'MSME-1', ''),
    ('FLA', 'Foreign liabilities and assets return', 'rbi', 'FLA return', ''),
    ('GSTR1', 'Outward supplies', 'gst', 'GSTR-1', ''),
    ('GSTR3B', 'Summary return and tax payment', 'gst', 'GSTR-3B', ''),
    ('PMT06', 'Monthly tax payment under QRMP', 'gst', 'PMT-06', ''),
    ('GSTR9', 'Annual return', 'gst', 'GSTR-9', ''),
    ('GSTR9C', 'Reconciliation statement', 'gst', 'GSTR-9C', ''),
    ('EINVOICE', 'E-invoicing', 'gst', 'E-invoicing', ''),
    ('LUT', 'Letter of undertaking for exports', 'gst', 'LUT (RFD-11)', ''),
    ('GSTR6', 'Input service distributor return', 'gst', 'GSTR-6', ''),
    ('ITC04', 'Goods sent for job work', 'gst', 'ITC-04', ''),
    ('EPF_ECR', 'EPF electronic challan-cum-return', 'labour', 'EPF ECR', ''),
    ('ESIC', 'ESIC contribution', 'labour', 'ESIC', ''),
    ('PT', 'Professional tax', 'labour', 'PT', ''),
    ('LWF', 'Labour welfare fund', 'labour', 'LWF', ''),
    ('LABOUR_ANNUAL', 'Unified annual labour return', 'labour', 'Annual labour return', ''),
    ('POSH', 'POSH annual report', 'labour', 'POSH report', ''),
    ('CONTRACT_LABOUR', 'Contract labour returns', 'labour', 'Contract labour returns', '');

-- Values from docs/plan.md 1.4, in paise: ₹1 crore = 1,00,00,000 rupees = 1,000,000,000 paise.
-- The plan gives no effective dates.
INSERT INTO thresholds (key, description, unit, value, source) VALUES
    ('mgt8_paid_up_min', 'MGT-8: paid-up capital of at least', 'paise', 10000000000, 'docs/plan.md 1.4 (₹10 crore)'),
    ('mgt8_turnover_min', 'MGT-8: turnover of at least', 'paise', 50000000000, 'docs/plan.md 1.4 (₹50 crore)'),
    ('xbrl_paid_up_min', 'AOC-4 XBRL: paid-up capital of at least', 'paise', 5000000000, 'docs/plan.md 1.4 (₹5 crore)'),
    ('xbrl_turnover_min', 'AOC-4 XBRL: turnover of at least', 'paise', 100000000000, 'docs/plan.md 1.4 (₹100 crore)'),
    ('gstr9_turnover_min', 'GSTR-9: GST turnover above', 'paise', 2000000000, 'docs/plan.md 1.4 (₹2 crore)'),
    ('epf_employees_min', 'EPF: employees, at least', 'count', 20, 'docs/plan.md 1.4 (20+)'),
    ('esic_employees_min', 'ESIC: employees, at least', 'count', 10, 'docs/plan.md 1.4 (10+)'),
    ('posh_employees_min', 'POSH annual report: employees, at least', 'count', 10, 'docs/plan.md 1.4 (10+)');

INSERT INTO applicability_rules (id, description, condition, forms) VALUES
    ('R01', 'Company (always)', $$entity_type in ['private_limited', 'public_limited', 'opc']$$,
        '{ITR6,AOC4,ADT1,DIR3KYC,DPT3}'),
    ('R02', 'Company that is not a small company', $$entity_type in ['private_limited', 'public_limited', 'opc'] && small_company == false$$,
        '{MGT7}'),
    ('R03', 'Small company: MGT-7A instead of MGT-7', $$entity_type in ['private_limited', 'public_limited', 'opc'] && small_company == true$$,
        '{MGT7A}'),
    ('R04', 'Advance tax payable', $$pays_advance_tax == true$$, '{ADVANCE_TAX}'),
    ('R05', 'Paid-up capital ≥ ₹10 crore or turnover ≥ ₹50 crore',
        $$entity_type in ['private_limited', 'public_limited', 'opc'] && (paid_up_capital >= t_mgt8_paid_up_min || turnover_last_year >= t_mgt8_turnover_min)$$,
        '{MGT8}'),
    ('R06', 'Paid-up capital ≥ ₹5 crore or turnover ≥ ₹100 crore',
        $$entity_type in ['private_limited', 'public_limited', 'opc'] && (paid_up_capital >= t_xbrl_paid_up_min || turnover_last_year >= t_xbrl_turnover_min)$$,
        '{AOC4_XBRL}'),
    ('R07', 'Has subsidiaries', $$has_subsidiaries == true$$, '{AOC4_CFS}'),
    ('R08', 'Meets CSR thresholds', $$meets_csr_thresholds == true$$, '{CSR2}'),
    ('R09', 'Cost-audit sector', $$cost_audit_sector == true$$, '{CRA2,CRA4}'),
    ('R10', 'Micro or small suppliers unpaid beyond 45 days', $$mse_dues_over_45_days == true$$, '{MSME1}'),
    ('R11', 'Foreign investment', $$foreign_investment == true$$, '{FLA}'),
    ('R12', 'GST registered (per GSTIN)', $$gst_registered == true$$, '{GSTR1,GSTR3B}'),
    ('R13', 'QRMP: quarterly GSTR-1 and GSTR-3B, monthly PMT-06', $$gst_registered == true && any_gstin_qrmp == true$$, '{PMT06}'),
    ('R14', 'GST turnover above ₹2 crore', $$gst_registered == true && turnover_last_year > t_gstr9_turnover_min$$, '{GSTR9}'),
    ('R15', 'GST turnover above ₹5 crore', $$gst_turnover_above_5cr == true$$, '{EINVOICE,GSTR9C}'),
    ('R16', 'Exports', $$exports == true && gst_registered == true$$, '{LUT}'),
    ('R17', 'Common costs across GSTINs', $$common_costs_across_gstins == true$$, '{GSTR6}'),
    ('R18', 'Job work', $$job_work == true$$, '{ITC04}'),
    ('R19', 'Deducts TDS',
        $$any(['salary', 'rent', 'contractors', 'professionals', 'commission', 'interest', 'non_residents'], # in payment_types)$$,
        '{TDS_CHALLAN}'),
    ('R20', 'Pays salaries', $$'salary' in payment_types$$, '{TDS_SALARY,TDS_SALARY_CERT}'),
    ('R21', 'Pays residents (rent, contractors, professionals, commission, interest)',
        $$any(['rent', 'contractors', 'professionals', 'commission', 'interest'], # in payment_types)$$,
        '{TDS_RESIDENT,TDS_RESIDENT_CERT}'),
    ('R22', 'Pays non-residents', $$'non_residents' in payment_types$$, '{TDS_NONRESIDENT,NONRESIDENT_REMIT}'),
    ('R23', 'Collects TCS', $$collects_tcs == true$$, '{TCS}'),
    ('R24', 'Above tax-audit limit', $$above_tax_audit_limit == true$$, '{TAX_AUDIT}'),
    ('R25', 'Foreign group transactions', $$foreign_group_transactions == true$$, '{TP_REPORT}'),
    ('R26', 'Pays MAT', $$pays_mat == true$$, '{MAT_REPORT}'),
    ('R27', 'SFT transactions', $$sft_transactions == true$$, '{SFT}'),
    ('R28', 'Foreign tax paid', $$foreign_tax_paid == true$$, '{FOREIGN_TAX_CREDIT}'),
    ('R29', '20+ employees', $$employees_total >= t_epf_employees_min$$, '{EPF_ECR}'),
    ('R30', '10+ employees and any earning ≤ ₹21,000', $$employees_total >= t_esic_employees_min && employees_low_wage > 0$$, '{ESIC}'),
    ('R31', 'Employees in PT / LWF states', $$len(pt_lwf_states) > 0$$, '{PT,LWF}'),
    ('R32', 'Any employees', $$employees_total > 0$$, '{LABOUR_ANNUAL}'),
    ('R33', '10+ employees', $$employees_total >= t_posh_employees_min$$, '{POSH}'),
    ('R34', 'Contract labour', $$contract_labour == true$$, '{CONTRACT_LABOUR}');

-- +goose Down
DROP TABLE applicability_rules;
DROP TABLE thresholds;
DROP TABLE forms;
DELETE FROM question_sets WHERE version = 2;
