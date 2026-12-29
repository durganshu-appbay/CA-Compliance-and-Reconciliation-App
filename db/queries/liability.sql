-- name: TaxRateValues :many
SELECT value, effective_from, effective_to FROM tax_rates WHERE key = $1 AND value IS NOT NULL
ORDER BY effective_from NULLS FIRST;

-- name: MonthAfterDueRule :one
-- A form's monthly due-date rule (day N of the next month), for monthly filers.
SELECT params FROM due_date_rules
WHERE form_code = $1 AND kind = 'month_after' AND gst_frequency IN ('', 'monthly') AND params IS NOT NULL
ORDER BY id
LIMIT 1;

-- name: DueDateExtensions :many
SELECT period_start, new_due_date FROM due_date_extensions WHERE form_code = $1;
