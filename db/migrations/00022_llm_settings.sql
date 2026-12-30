-- A firm's language-model settings (Settings, AI model; admin only). The API key is stored only
-- encrypted with the master key from CA_SECRET_KEY, which is never in the database; key_last4 is
-- what the screen shows. With no row, the CA_LLM_* variables are used. Masking is always on and is
-- not a setting.

-- +goose Up
CREATE TABLE llm_settings (
    firm_id    bigint      PRIMARY KEY REFERENCES firms (id),
    provider   text        NOT NULL DEFAULT '',
    url        text        NOT NULL DEFAULT '',
    model      text        NOT NULL DEFAULT '',
    enabled    boolean     NOT NULL DEFAULT false,
    key_sealed bytea,      -- nonce + AES-256-GCM ciphertext; NULL: no key
    key_last4  text        NOT NULL DEFAULT '',
    updated_by bigint      NOT NULL REFERENCES users (id),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK ((key_sealed IS NULL) = (key_last4 = ''))
);

GRANT SELECT, INSERT, UPDATE ON llm_settings TO ca_runtime;

-- +goose Down
DROP TABLE llm_settings;
