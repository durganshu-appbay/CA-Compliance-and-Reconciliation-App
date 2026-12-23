-- Spec 1, 1.5: due dates as data (CLAUDE.md rule 6), extensions, forms already filed (1.3 H),
-- and the onboarding date that the backlog is counted from. All "needs CA check".
--
-- A due-date rule has a kind and its parameters:
--   month_after    monthly; day N of the next month. {"day": 11}; "march_day" overrides the day
--                  for March (TDS: 30 April for March).
--   after_quarter  quarterly; day N of the month after the quarter ends. {"day": 13}
--   dates          one date (MM-DD) per period: 1 = yearly, 2 = half-yearly, 4 = quarterly,
--                  in financial-year order. "anchor": "start" = first such date on or after the
--                  period starts; "end" = first such date after the period ends.
--   after_agm      yearly; N days after the AGM for that financial year. {"days": 30}
--   ongoing        no periodic return (e-invoicing: each invoice as it is issued).
-- params NULL means the plan does not give the due date: the calendar shows "cannot decide".
-- gst_frequency limits a GST rule to GSTINs filing monthly or QRMP; '' means any.

-- +goose Up
ALTER TABLE companies ADD COLUMN onboarded_on date NOT NULL DEFAULT current_date;

CREATE TABLE due_date_rules (
    id             text    PRIMARY KEY,
    form_code      text    NOT NULL REFERENCES forms (code),
    kind           text    NOT NULL CHECK (kind IN ('month_after', 'after_quarter', 'dates', 'after_agm', 'ongoing')),
    params         jsonb,
    gst_frequency  text    NOT NULL DEFAULT '' CHECK (gst_frequency IN ('', 'monthly', 'qrmp')),
    description    text    NOT NULL,
    source         text    NOT NULL,
    effective_from date,
    effective_to   date,
    ca_checked     boolean NOT NULL DEFAULT false
);

-- A changed due date for one period of a form (an extension notified by the government).
CREATE TABLE due_date_extensions (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    form_code    text NOT NULL REFERENCES forms (code),
    period_start date NOT NULL,
    new_due_date date NOT NULL,
    notification text NOT NULL,
    UNIQUE (form_code, period_start)
);

-- A form recorded as filed. scope is the GSTIN for GST forms, '' otherwise.
CREATE TABLE company_filings (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    firm_id      bigint      NOT NULL REFERENCES firms (id),
    company_id   bigint      NOT NULL REFERENCES companies (id),
    form_code    text        NOT NULL REFERENCES forms (code),
    scope        text        NOT NULL DEFAULT '',
    period_start date        NOT NULL,
    ack_no       text        NOT NULL CHECK (ack_no <> ''),
    filed_on     date        NOT NULL,
    recorded_by  bigint      NOT NULL REFERENCES users (id),
    recorded_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (company_id, form_code, scope, period_start)
);

GRANT SELECT ON due_date_rules, due_date_extensions TO ca_runtime;
GRANT SELECT, INSERT ON company_filings TO ca_runtime;

INSERT INTO due_date_rules (id, form_code, kind, params, gst_frequency, description, source) VALUES
    ('D01', 'GSTR1', 'month_after', '{"day": 11}', 'monthly', '11th of next month', 'docs/plan.md 1.5'),
    ('D02', 'GSTR1', 'after_quarter', '{"day": 13}', 'qrmp', 'QRMP: 13th after the quarter', 'docs/plan.md 1.5'),
    ('D03', 'GSTR3B', 'month_after', '{"day": 20}', 'monthly', '20th of next month', 'docs/plan.md 1.5'),
    ('D04', 'GSTR3B', 'after_quarter', NULL, 'qrmp', 'QRMP: 22nd or 24th after the quarter, by state; which states file on which day is not in the plan', 'docs/plan.md 1.5'),
    ('D05', 'TDS_CHALLAN', 'month_after', '{"day": 7, "march_day": 30}', '', '7th of next month (30 April for March)', 'docs/plan.md 1.5'),
    ('D06', 'TDS_SALARY', 'dates', '{"dates": ["07-31", "10-31", "01-31", "05-31"], "anchor": "start"}', '', '31 Jul, 31 Oct, 31 Jan, 31 May', 'docs/plan.md 1.5'),
    ('D07', 'TDS_RESIDENT', 'dates', '{"dates": ["07-31", "10-31", "01-31", "05-31"], "anchor": "start"}', '', '31 Jul, 31 Oct, 31 Jan, 31 May', 'docs/plan.md 1.5'),
    ('D08', 'TDS_NONRESIDENT', 'dates', '{"dates": ["07-31", "10-31", "01-31", "05-31"], "anchor": "start"}', '', '31 Jul, 31 Oct, 31 Jan, 31 May', 'docs/plan.md 1.5'),
    ('D09', 'TCS', 'after_quarter', '{"day": 15}', '', '15th after the quarter', 'docs/plan.md 1.5'),
    ('D10', 'EPF_ECR', 'month_after', '{"day": 15}', '', '15th of next month', 'docs/plan.md 1.5'),
    ('D11', 'ESIC', 'month_after', '{"day": 15}', '', '15th of next month', 'docs/plan.md 1.5'),
    ('D12', 'ADVANCE_TAX', 'dates', '{"dates": ["06-15", "09-15", "12-15", "03-15"], "anchor": "start"}', '', '15 Jun, 15 Sep, 15 Dec, 15 Mar', 'docs/plan.md 1.5'),
    ('D13', 'TDS_SALARY_CERT', 'dates', '{"dates": ["06-15"], "anchor": "end"}', '', '15 June', 'docs/plan.md 1.5'),
    ('D14', 'DPT3', 'dates', '{"dates": ["06-30"], "anchor": "end"}', '', '30 June', 'docs/plan.md 1.5'),
    ('D15', 'MSME1', 'dates', '{"dates": ["10-31", "04-30"], "anchor": "start"}', '', '30 April, 31 October', 'docs/plan.md 1.5'),
    ('D16', 'TAX_AUDIT', 'dates', '{"dates": ["09-30"], "anchor": "end"}', '', '30 September', 'docs/plan.md 1.5'),
    ('D17', 'ITR6', 'dates', '{"dates": ["10-31"], "anchor": "end"}', '', '31 October', 'docs/plan.md 1.5'),
    ('D18', 'TP_REPORT', 'dates', '{"dates": ["10-31"], "anchor": "end"}', '', '31 October', 'docs/plan.md 1.5'),
    ('D19', 'AOC4', 'after_agm', '{"days": 30}', '', '30 days after the AGM', 'docs/plan.md 1.5'),
    ('D20', 'MGT7', 'after_agm', '{"days": 60}', '', '60 days after the AGM', 'docs/plan.md 1.5'),
    ('D21', 'GSTR9', 'dates', '{"dates": ["12-31"], "anchor": "end"}', '', '31 December', 'docs/plan.md 1.5'),
    ('D22', 'GSTR9C', 'dates', '{"dates": ["12-31"], "anchor": "end"}', '', '31 December', 'docs/plan.md 1.5'),
    ('D23', 'FLA', 'dates', '{"dates": ["07-15"], "anchor": "end"}', '', '15 July', 'docs/plan.md 1.5'),
    ('D24', 'EINVOICE', 'ongoing', '{}', '', 'Each invoice as it is issued', 'docs/plan.md 1.4'),
    -- Not given in the plan: stored without a value until a CA supplies it.
    ('D25', 'PMT06', 'month_after', NULL, 'qrmp', 'Monthly payment under QRMP', 'not in docs/plan.md'),
    ('D26', 'GSTR6', 'month_after', NULL, '', 'Input service distributor return', 'not in docs/plan.md'),
    ('D27', 'ITC04', 'dates', NULL, '', 'Goods sent for job work', 'not in docs/plan.md'),
    ('D28', 'LUT', 'dates', NULL, '', 'Letter of undertaking for exports', 'not in docs/plan.md'),
    ('D29', 'DIR3KYC', 'dates', NULL, '', 'Director KYC', 'not in docs/plan.md'),
    ('D30', 'ADT1', 'after_agm', NULL, '', 'Appointment of auditor', 'not in docs/plan.md'),
    ('D31', 'MGT7A', 'after_agm', NULL, '', 'Annual return of a small company', 'not in docs/plan.md'),
    ('D32', 'MGT8', 'after_agm', NULL, '', 'Certification of the annual return', 'not in docs/plan.md'),
    ('D33', 'AOC4_XBRL', 'after_agm', NULL, '', 'Financial statements in XBRL', 'not in docs/plan.md'),
    ('D34', 'AOC4_CFS', 'after_agm', NULL, '', 'Consolidated financial statements', 'not in docs/plan.md'),
    ('D35', 'CSR2', 'dates', NULL, '', 'CSR report', 'not in docs/plan.md'),
    ('D36', 'CRA2', 'dates', NULL, '', 'Appointment of cost auditor', 'not in docs/plan.md'),
    ('D37', 'CRA4', 'dates', NULL, '', 'Cost audit report', 'not in docs/plan.md'),
    ('D38', 'TDS_RESIDENT_CERT', 'dates', NULL, '', 'Form 131 (old 16A)', 'not in docs/plan.md'),
    ('D39', 'NONRESIDENT_REMIT', 'dates', NULL, '', 'Form 145/146 (old 15CA/CB)', 'not in docs/plan.md'),
    ('D40', 'SFT', 'dates', NULL, '', 'Form 165 (old 61A)', 'not in docs/plan.md'),
    ('D41', 'FOREIGN_TAX_CREDIT', 'dates', NULL, '', 'Form 67', 'not in docs/plan.md'),
    ('D42', 'MAT_REPORT', 'dates', NULL, '', 'Form 66 (old 29B)', 'not in docs/plan.md'),
    ('D43', 'PT', 'month_after', NULL, '', 'Professional tax, per state', 'not in docs/plan.md'),
    ('D44', 'LWF', 'dates', NULL, '', 'Labour welfare fund, per state', 'not in docs/plan.md'),
    ('D45', 'LABOUR_ANNUAL', 'dates', NULL, '', 'Unified annual labour return', 'not in docs/plan.md'),
    ('D46', 'POSH', 'dates', NULL, '', 'POSH annual report', 'not in docs/plan.md'),
    ('D47', 'CONTRACT_LABOUR', 'dates', NULL, '', 'Contract labour returns', 'not in docs/plan.md');

-- +goose Down
DROP TABLE company_filings;
DROP TABLE due_date_extensions;
DROP TABLE due_date_rules;
ALTER TABLE companies DROP COLUMN onboarded_on;
