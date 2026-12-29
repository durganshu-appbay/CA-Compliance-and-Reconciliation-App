-- Spec 2, 4g: payroll returns (plan 2.3): the EPF ECR and the ESIC monthly contribution file, from
-- the salary register uploaded on the Documents tab (SALARY_REGISTER) in this app's CSV template
-- (docs/payroll.md). The register is read when it is uploaded, like the portal downloads.
--
-- Rates and ceilings are data. [ASSUMPTION] Entered from memory on 2026-12-29, as the developer
-- agreed, and "needs CA check": EPF 12% of EPF wages, EPS 8.33% of EPS wages, the EPS and EDLI
-- wage ceiling Rs 15,000; ESI 0.75% (employee) and 3.25% (employer), for wages up to Rs 21,000.

-- +goose Up
ALTER TABLE portal_reads DROP CONSTRAINT portal_reads_kind_check;
ALTER TABLE portal_reads ADD CONSTRAINT portal_reads_kind_check
    CHECK (kind IN ('gstr1', 'gstr3b', 'gstr2b', 'form26as', 'salary_register', 'not_read'));

CREATE TABLE salary_rows (
    id               bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    firm_id          bigint  NOT NULL REFERENCES firms (id),
    read_id          bigint  NOT NULL REFERENCES portal_reads (id),
    position         integer NOT NULL,
    employee_code    text    NOT NULL,
    name             text    NOT NULL CHECK (name <> ''),
    uan              text    NOT NULL DEFAULT '',
    esic_ip          text    NOT NULL DEFAULT '',
    gross_paise      bigint  NOT NULL CHECK (gross_paise >= 0),
    epf_wages_paise  bigint  NOT NULL CHECK (epf_wages_paise >= 0),
    days_paid        integer NOT NULL CHECK (days_paid >= 0),
    ncp_days         integer NOT NULL CHECK (ncp_days >= 0),
    eps_member       boolean NOT NULL,
    last_working_day date,
    esic_reason      text    NOT NULL DEFAULT '',
    UNIQUE (read_id, position)
);

INSERT INTO tax_rates (key, description, unit, value, source) VALUES
    ('epf_employee_rate', 'EPF: employee share, of EPF wages', 'bp', 1200, 'From memory; needs CA check'),
    ('eps_rate', 'EPS: employer share diverted to pension, of EPS wages', 'bp', 833, 'From memory; needs CA check'),
    ('esi_employee_rate', 'ESI: employee share, of wages', 'bp', 75, 'From memory; needs CA check'),
    ('esi_employer_rate', 'ESI: employer share, of wages', 'bp', 325, 'From memory; needs CA check');
INSERT INTO thresholds (key, description, unit, value, source) VALUES
    ('eps_wage_ceiling', 'EPS and EDLI: wages counted up to', 'paise', 1500000, 'From memory (Rs 15,000); needs CA check'),
    ('esi_wage_limit', 'ESI: employees with wages up to', 'paise', 2100000, 'From memory (Rs 21,000); needs CA check');

GRANT SELECT, INSERT ON salary_rows TO ca_runtime;

-- +goose Down
DELETE FROM thresholds WHERE key IN ('eps_wage_ceiling', 'esi_wage_limit');
DELETE FROM tax_rates WHERE key IN ('epf_employee_rate', 'eps_rate', 'esi_employee_rate', 'esi_employer_rate');
DROP TABLE salary_rows;
ALTER TABLE portal_reads DROP CONSTRAINT portal_reads_kind_check;
ALTER TABLE portal_reads ADD CONSTRAINT portal_reads_kind_check
    CHECK (kind IN ('gstr1', 'gstr3b', 'gstr2b', 'form26as', 'not_read'));
