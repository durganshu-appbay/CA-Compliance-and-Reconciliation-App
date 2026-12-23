-- Spec 1, 1.6: files uploaded for a company's required documents. The file itself is kept by
-- the document store (CA_DOCUMENTS_DIR), never in PostgreSQL; this table holds what is known
-- about it. storage_key is a random name under the firm and company folders; the original
-- name is kept only here, never used in a path.
--
-- Files are never deleted: Replace and Remove set removed_by and removed_at on the old row, so
-- the history stays. period is "YYYY-MM" for monthly documents, a financial year such as
-- "2026-27" for yearly ones, and NULL for the others.
--
-- Files are stored unencrypted during development (plan 1.7 asks for an encrypted folder).

-- +goose Up
CREATE TABLE company_documents (
    id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    firm_id       bigint      NOT NULL REFERENCES firms (id),
    company_id    bigint      NOT NULL REFERENCES companies (id),
    document_code text        NOT NULL REFERENCES document_requirements (code),
    period        text        CHECK (period ~ '^[0-9]{4}-([0-9]{2})$'),
    original_name text        NOT NULL CHECK (original_name <> '' AND length(original_name) <= 255),
    storage_key   text        NOT NULL UNIQUE CHECK (storage_key ~ '^firm-[0-9]+/company-[0-9]+/[0-9a-f]{32}$'),
    file_type     text        NOT NULL,
    size          bigint      NOT NULL CHECK (size > 0),
    sha256        text        NOT NULL CHECK (sha256 ~ '^[0-9a-f]{64}$'),
    uploaded_by   bigint      NOT NULL REFERENCES users (id),
    uploaded_at   timestamptz NOT NULL DEFAULT now(),
    removed_by    bigint      REFERENCES users (id),
    removed_at    timestamptz,
    CHECK ((removed_by IS NULL) = (removed_at IS NULL))
);

CREATE INDEX company_documents_current ON company_documents (company_id, document_code, period)
    WHERE removed_at IS NULL;

-- The server may add rows and mark them removed, nothing else: no deletes, no other changes.
GRANT SELECT, INSERT ON company_documents TO ca_runtime;
GRANT UPDATE (removed_by, removed_at) ON company_documents TO ca_runtime;

-- +goose Down
DROP TABLE company_documents;
