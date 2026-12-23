-- Permissions for the server's role (created by db/setup-roles.sql).
-- Every later migration that adds a table must grant that table to ca_runtime itself.
-- The audit log gets only SELECT and INSERT, so the server cannot change or delete entries,
-- and as a non-owner it cannot drop or disable the append-only trigger.

-- +goose Up
GRANT SELECT, INSERT, UPDATE, DELETE ON firms, users, sessions, companies TO ca_runtime;
GRANT SELECT, INSERT ON audit_log TO ca_runtime;

-- +goose Down
REVOKE ALL ON firms, users, sessions, companies, audit_log FROM ca_runtime;
