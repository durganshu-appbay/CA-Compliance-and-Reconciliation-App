-- Spec 1, 1.3: onboarding questions, stored as a versioned JSON question tree (plan 1.7), and
-- each company's answers. A question shows only when its "showIf" expression (expr-lang/expr,
-- over the other answers) is true; the server evaluates it. Questions ask for facts; the
-- thresholds that turn facts into forms are rules (3c), not part of the questions.
--
-- Not asked, because the company details (1.2) already hold them: date of incorporation,
-- number of GSTINs and their filing frequency. "10 or more employees" is derived from the
-- employee count. Forms already filed this year (section H) are recorded in 3d, which has the
-- forms catalogue to match them against.

-- +goose Up
CREATE TABLE question_sets (
    version    integer     PRIMARY KEY,
    definition jsonb       NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE company_answers (
    firm_id      bigint      NOT NULL REFERENCES firms (id),
    company_id   bigint      NOT NULL REFERENCES companies (id),
    question_key text        NOT NULL,
    value        jsonb       NOT NULL,
    answered_by  bigint      NOT NULL REFERENCES users (id),
    answered_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (company_id, question_key)
);

GRANT SELECT ON question_sets TO ca_runtime;
GRANT SELECT, INSERT, UPDATE, DELETE ON company_answers TO ca_runtime;

INSERT INTO question_sets (version, definition) VALUES (1, $json$
{
  "sections": [
    {
      "key": "A", "title": "A. Type and age",
      "questions": [
        { "key": "entity_type", "type": "single", "text": "What type of entity is it?",
          "options": [
            { "value": "private_limited", "label": "Private limited company" },
            { "value": "public_limited", "label": "Public limited company" },
            { "value": "opc", "label": "One person company (OPC)" },
            { "value": "llp", "label": "LLP" },
            { "value": "partnership", "label": "Partnership firm" },
            { "value": "proprietorship", "label": "Proprietorship" } ] },
        { "key": "is_subsidiary", "type": "yes_no", "text": "Is it a subsidiary of another company?",
          "showIf": "entity_type in ['private_limited', 'public_limited', 'opc']" },
        { "key": "has_subsidiaries", "type": "yes_no", "text": "Does it have subsidiaries?",
          "showIf": "entity_type in ['private_limited', 'public_limited', 'opc']" },
        { "key": "small_company", "type": "yes_no", "text": "Is it a small company under the Companies Act?",
          "showIf": "entity_type in ['private_limited', 'public_limited', 'opc']" },
        { "key": "dpiit_startup", "type": "yes_no", "text": "Is it a DPIIT-recognised start-up?" },
        { "key": "msme_category", "type": "single", "text": "What is its MSME category?",
          "options": [
            { "value": "none", "label": "Not an MSME" },
            { "value": "micro", "label": "Micro" },
            { "value": "small", "label": "Small" },
            { "value": "medium", "label": "Medium" } ] }
      ]
    },
    {
      "key": "B", "title": "B. Sector and business",
      "questions": [
        { "key": "sector", "type": "single", "text": "Which sector is it in?",
          "options": [
            { "value": "it_services", "label": "IT / services" },
            { "value": "manufacturing", "label": "Manufacturing" },
            { "value": "trading", "label": "Trading" },
            { "value": "real_estate", "label": "Real estate" },
            { "value": "healthcare", "label": "Healthcare" },
            { "value": "insurance", "label": "Insurance" },
            { "value": "nbfc", "label": "NBFC" },
            { "value": "ecommerce", "label": "E-commerce" },
            { "value": "other", "label": "Other" } ] },
        { "key": "supplies", "type": "single", "text": "Does it supply goods, services or both?",
          "options": [
            { "value": "goods", "label": "Goods" },
            { "value": "services", "label": "Services" },
            { "value": "both", "label": "Both" } ] },
        { "key": "sells_on_marketplaces", "type": "yes_no", "text": "Does it sell on online marketplaces?" },
        { "key": "holds_stock", "type": "yes_no", "text": "Does it hold stock?",
          "showIf": "supplies in ['goods', 'both']" },
        { "key": "job_work", "type": "yes_no", "text": "Does it send goods for job work?",
          "showIf": "supplies in ['goods', 'both']" }
      ]
    },
    {
      "key": "C", "title": "C. Size",
      "questions": [
        { "key": "turnover_last_year", "type": "money", "text": "Turnover last financial year" },
        { "key": "turnover_expected", "type": "money", "text": "Expected turnover this financial year" },
        { "key": "paid_up_capital", "type": "money", "text": "Paid-up capital",
          "showIf": "entity_type in ['private_limited', 'public_limited', 'opc']" },
        { "key": "net_worth", "type": "money", "allowNegative": true, "text": "Net worth (last audited balance sheet)" },
        { "key": "net_profit", "type": "money", "allowNegative": true, "text": "Net profit last financial year (a loss is negative)" },
        { "key": "employees_total", "type": "integer", "text": "How many employees in total?" },
        { "key": "employees_by_state", "type": "state_counts", "text": "Employees in each state",
          "showIf": "(employees_total ?? 0) > 0" },
        { "key": "employees_low_wage", "type": "integer", "text": "How many employees earn ₹21,000 a month or less?",
          "showIf": "(employees_total ?? 0) > 0" },
        { "key": "contract_labour", "type": "yes_no", "text": "Does it engage contract labour?" },
        { "key": "office_states", "type": "integer", "text": "In how many states does it have offices?" }
      ]
    },
    {
      "key": "D", "title": "D. GST",
      "questions": [
        { "key": "gst_registered", "type": "yes_no", "text": "Is it registered for GST?",
          "help": "Each GSTIN and its filing frequency are entered in the company's details." },
        { "key": "gst_turnover_above_5cr", "type": "yes_no", "text": "Is its GST turnover above ₹5 crore?",
          "showIf": "gst_registered == true" },
        { "key": "exports", "type": "yes_no", "text": "Does it export goods or services?" },
        { "key": "has_lut", "type": "yes_no", "text": "Does it have a Letter of Undertaking (LUT) for exports?",
          "showIf": "exports == true && gst_registered == true" },
        { "key": "common_costs_across_gstins", "type": "yes_no", "text": "Does it share common costs across its GSTINs?",
          "showIf": "gst_registered == true" },
        { "key": "reverse_charge_services", "type": "yes_no", "text": "Does it receive services taxed under reverse charge?",
          "showIf": "gst_registered == true" }
      ]
    },
    {
      "key": "E", "title": "E. Income tax and TDS",
      "questions": [
        { "key": "tax_regime", "type": "single", "text": "Which income-tax regime does it follow?",
          "options": [
            { "value": "normal", "label": "Normal rates" },
            { "value": "concessional", "label": "A concessional regime" },
            { "value": "not_sure", "label": "Not sure" } ] },
        { "key": "above_tax_audit_limit", "type": "yes_no", "text": "Is its turnover above the tax-audit limit?" },
        { "key": "cash_above_5_percent", "type": "yes_no", "text": "Are its cash receipts or cash payments more than 5% of the total?" },
        { "key": "payment_types", "type": "multi", "text": "Which of these payments does it make?",
          "options": [
            { "value": "salary", "label": "Salary" },
            { "value": "rent", "label": "Rent" },
            { "value": "contractors", "label": "Contractors" },
            { "value": "professionals", "label": "Professional fees" },
            { "value": "commission", "label": "Commission" },
            { "value": "interest", "label": "Interest" },
            { "value": "non_residents", "label": "Payments to non-residents" } ] },
        { "key": "collects_tcs", "type": "yes_no", "text": "Does it collect tax at source (TCS)?" },
        { "key": "foreign_group_transactions", "type": "yes_no", "text": "Does it transact with foreign group companies?" },
        { "key": "pays_advance_tax", "type": "yes_no", "text": "Does it pay advance tax?" },
        { "key": "sft_transactions", "type": "yes_no", "text": "Does it have transactions to report in an SFT return?" },
        { "key": "foreign_tax_paid", "type": "yes_no", "text": "Has it paid tax in another country?" }
      ]
    },
    {
      "key": "F", "title": "F. Company law",
      "showIf": "entity_type in ['private_limited', 'public_limited', 'opc']",
      "questions": [
        { "key": "last_agm_date", "type": "date", "text": "Date of the last AGM" },
        { "key": "loans_or_deposits", "type": "yes_no", "text": "Has it taken loans or deposits?" },
        { "key": "mse_dues_over_45_days", "type": "yes_no", "text": "Does it owe micro or small suppliers for more than 45 days?" },
        { "key": "meets_csr_thresholds", "type": "yes_no", "text": "Does it meet the CSR thresholds?" },
        { "key": "cost_audit_sector", "type": "yes_no", "text": "Is it in a sector that needs a cost audit?" },
        { "key": "foreign_investment", "type": "yes_no", "text": "Does it have foreign investment in it, or invest abroad?" }
      ]
    },
    {
      "key": "G", "title": "G. Labour",
      "questions": [
        { "key": "pf_registered", "type": "yes_no", "text": "Is it registered for PF?" },
        { "key": "esic_registered", "type": "yes_no", "text": "Is it registered for ESIC?" },
        { "key": "pt_lwf_states", "type": "states", "text": "In which states does it pay professional tax or labour welfare fund?",
          "showIf": "(employees_total ?? 0) > 0" }
      ]
    },
    {
      "key": "H", "title": "H. History",
      "questions": [
        { "key": "previous_ca", "type": "text", "text": "Previous CA firm" },
        { "key": "previous_software", "type": "text", "text": "Accounting software used before" },
        { "key": "open_notices", "type": "yes_no", "text": "Are there open notices or demands?" },
        { "key": "open_notices_details", "type": "text", "text": "Which notices or demands?",
          "showIf": "open_notices == true" },
        { "key": "unpaid_tax_dues", "type": "yes_no", "text": "Are there known unpaid tax dues?" },
        { "key": "unpaid_tax_dues_details", "type": "text", "text": "Which dues?",
          "showIf": "unpaid_tax_dues == true" }
      ]
    }
  ]
}
$json$);

-- +goose Down
DROP TABLE company_answers;
DROP TABLE question_sets;
