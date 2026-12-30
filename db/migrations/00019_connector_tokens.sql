-- Spec 2, 4j: the Tally connector for web mode (plan 2.1). A small Windows service on the PC
-- with TallyPrime asks the cloud server over HTTPS for the firm's requests to Tally, sends them
-- to TallyPrime and returns its answers. It signs in with a token made by
-- "server create-connector-token"; only the token's SHA-256 is stored.

-- +goose Up
CREATE TABLE connector_tokens (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    firm_id      bigint      NOT NULL REFERENCES firms (id),
    name         text        NOT NULL CHECK (name <> ''),
    token_hash   bytea       NOT NULL UNIQUE,
    created_at   timestamptz NOT NULL DEFAULT now(),
    last_seen_at timestamptz,
    revoked_at   timestamptz
);

GRANT SELECT, INSERT, UPDATE ON connector_tokens TO ca_runtime;

-- +goose Down
DROP TABLE connector_tokens;
