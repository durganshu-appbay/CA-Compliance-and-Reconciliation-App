-- name: ListForms :many
SELECT code, name, authority, number_new, number_old FROM forms ORDER BY authority, code;

-- name: ListThresholds :many
SELECT key, description, value, effective_from, effective_to, ca_checked FROM thresholds;

-- name: ListApplicabilityRules :many
SELECT id, description, condition, forms, effective_from, effective_to, ca_checked
FROM applicability_rules ORDER BY id;
