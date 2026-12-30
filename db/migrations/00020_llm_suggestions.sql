-- Spec 2, 4k: the language model's suggestions (plan 2.7: label matching through the LLM, with
-- masking). For now: a category for a Tally ledger no rule categorises. A suggestion is only a
-- hint next to the choice; a person chooses the category (ledger_category_choices).

-- +goose Up
CREATE TABLE ledger_category_suggestions (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    firm_id      bigint      NOT NULL REFERENCES firms (id),
    company_id   bigint      NOT NULL REFERENCES companies (id),
    ledger_guid  text        NOT NULL,
    category     text        NOT NULL REFERENCES ledger_categories (code),
    model        text        NOT NULL,
    suggested_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (company_id, ledger_guid)
);

GRANT SELECT, INSERT, UPDATE ON ledger_category_suggestions TO ca_runtime;

-- +goose Down
DROP TABLE ledger_category_suggestions;
