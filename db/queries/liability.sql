-- name: MonthAfterDueRule :one
-- A form's monthly due-date rule (day N of the next month), for monthly filers; its parameters
-- are compliance values ('due.<id>').
SELECT id FROM due_date_rules
WHERE form_code = $1 AND kind = 'month_after' AND gst_frequency IN ('', 'monthly')
ORDER BY id
LIMIT 1;

-- name: DueDateExtensions :many
SELECT period_start, new_due_date FROM due_date_extensions WHERE form_code = $1;
