-- name: LatestQuestionSet :one
SELECT version, definition FROM question_sets ORDER BY version DESC LIMIT 1;

-- name: ListCompanyAnswers :many
SELECT question_key, value FROM company_answers WHERE company_id = $1;

-- name: UpsertCompanyAnswer :exec
INSERT INTO company_answers (firm_id, company_id, question_key, value, answered_by)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (company_id, question_key)
DO UPDATE SET value = EXCLUDED.value, answered_by = EXCLUDED.answered_by, answered_at = now();

-- name: DeleteCompanyAnswer :exec
DELETE FROM company_answers WHERE company_id = $1 AND question_key = $2;
