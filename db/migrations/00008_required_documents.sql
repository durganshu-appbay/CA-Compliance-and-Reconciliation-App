-- Spec 1, 1.6: the documents to collect from a company. Each document has a condition, an
-- expr-lang/expr expression over the same inputs as the applicability rules (the onboarding
-- answers and derived facts), decided the same way: true = needed; "cannot decide" while an
-- input it reads is unknown. All "needs CA check".
--
-- Derived facts (from the company details): accounting_software (tally, other or none; unknown
-- until it is entered), gstin_count, mid_year (onboarded in a month other than April).
-- not_in_tally: needed only when the books are not in Tally (plan: "only if not in Tally").
--
-- Plan 1.6's "Large companies (extra)" gives no size test, so each extra document is tied to the
-- fact that calls for it (several GSTINs, e-invoicing turnover, staff in several states, etc.).

-- +goose Up
CREATE TABLE document_requirements (
    code         text    PRIMARY KEY,
    name         text    NOT NULL,
    grouping     text    NOT NULL CHECK (grouping IN ('once', 'monthly', 'yearly', 'extra')),
    condition    text    NOT NULL,
    not_in_tally boolean NOT NULL DEFAULT false,
    position     integer NOT NULL,
    ca_checked   boolean NOT NULL DEFAULT false
);

GRANT SELECT ON document_requirements TO ca_runtime;

INSERT INTO document_requirements (code, name, grouping, condition, not_in_tally, position) VALUES
    ('PAN', 'PAN', 'once', 'true', false, 1),
    ('CIN_CERT', 'Certificate of incorporation (CIN)', 'once', $$entity_type in ['private_limited', 'public_limited', 'opc']$$, false, 2),
    ('MOA_AOA', 'MOA and AOA', 'once', $$entity_type in ['private_limited', 'public_limited', 'opc']$$, false, 3),
    ('TAN', 'TAN allotment letter', 'once', $$len(payment_types) > 0 || collects_tcs == true$$, false, 4),
    ('GST_CERTS', 'GST registration certificates', 'once', $$gst_registered == true$$, false, 5),
    ('DIRECTOR_KYC', 'Directors'' PAN, DIN and Aadhaar', 'once', $$entity_type in ['private_limited', 'public_limited', 'opc']$$, false, 6),
    ('BANK_DETAILS', 'Bank account details', 'once', 'true', false, 7),
    ('SHAREHOLDING', 'Shareholding list', 'once', $$entity_type in ['private_limited', 'public_limited', 'opc']$$, false, 8),
    ('AUDITED_FS', 'Last year''s audited financial statements', 'once', 'true', false, 9),
    ('LAST_ITR', 'Last year''s income-tax return', 'once', 'true', false, 10),
    ('TAX_AUDIT_REPORT', 'Last year''s tax audit report', 'once', $$above_tax_audit_limit == true$$, false, 11),
    ('OPENING_TB', 'Opening trial balance', 'once', $$mid_year == true$$, false, 12),
    ('PF_REG', 'PF registration', 'once', $$pf_registered == true$$, false, 13),
    ('ESIC_REG', 'ESIC registration', 'once', $$esic_registered == true$$, false, 14),
    ('PT_LWF_REG', 'PT and LWF registrations', 'once', $$len(pt_lwf_states) > 0$$, false, 15),
    ('UDYAM', 'Udyam registration', 'once', $$msme_category in ['micro', 'small', 'medium']$$, false, 16),
    ('LUT_DOC', 'Letter of undertaking (LUT)', 'once', $$has_lut == true$$, false, 17),
    ('BANK_STATEMENTS', 'Bank statements', 'monthly', 'true', true, 20),
    ('SALES_INVOICES', 'Sales invoices', 'monthly', 'true', true, 21),
    ('PURCHASE_BILLS', 'Purchase bills and expense receipts', 'monthly', 'true', true, 22),
    ('SALARY_REGISTER', 'Salary register', 'monthly', $$employees_total > 0$$, true, 23),
    ('TAX_CHALLANS', 'Tax challans', 'monthly', 'true', true, 24),
    ('GST_FILED', 'GST portal downloads: filed GSTR-1 and GSTR-3B', 'monthly', $$gst_registered == true$$, false, 25),
    ('GSTR2B', 'GST portal download: GSTR-2B', 'monthly', $$gst_registered == true$$, false, 26),
    ('FORM168_AIS', 'Form 168 (old 26AS) and AIS', 'yearly', 'true', false, 30),
    ('CUSTOMER_TDS', 'TDS certificates from customers', 'yearly', 'true', false, 31),
    ('FIXED_ASSETS', 'Fixed-asset register', 'yearly', 'true', false, 32),
    ('STOCK_STATEMENT', 'Stock statement', 'yearly', $$holds_stock == true$$, false, 33),
    ('RELATED_PARTIES', 'Related-party list', 'yearly', 'true', false, 34),
    ('MINUTES', 'Board and AGM minutes', 'yearly', $$entity_type in ['private_limited', 'public_limited', 'opc']$$, false, 35),
    ('ERP_EXPORTS', 'ERP exports', 'extra', $$accounting_software == 'other'$$, false, 40),
    ('PER_GSTIN_DATA', 'Data for each GSTIN', 'extra', $$gstin_count > 1$$, false, 41),
    ('EINVOICE_EWAY', 'E-invoice and e-way bill registers', 'extra', $$gst_turnover_above_5cr == true$$, false, 42),
    ('STATE_PAYROLL', 'Payroll for each state', 'extra', $$len(employees_by_state) > 1$$, false, 43),
    ('CONTRACTOR_RECORDS', 'Contractor records', 'extra', $$contract_labour == true$$, false, 44),
    ('TP_DOCS', 'Transfer pricing documents', 'extra', $$foreign_group_transactions == true$$, false, 45),
    ('SUBSIDIARY_FS', 'Subsidiaries'' financial statements', 'extra', $$has_subsidiaries == true$$, false, 46),
    ('CSR_RECORDS', 'CSR records', 'extra', $$meets_csr_thresholds == true$$, false, 47);

-- +goose Down
DROP TABLE document_requirements;
