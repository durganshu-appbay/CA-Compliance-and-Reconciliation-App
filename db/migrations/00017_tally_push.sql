-- Spec 2, 4h: push to Tally (plan 2.4). An entry for Tally is proposed by any role, approved by
-- the CA, previewed as the exact XML Tally will get, pushed with the app's tag in its narration,
-- logged with Tally's answer, then confirmed by pulling the books again; the finding it was made
-- for is reconciled again. Approving and pushing are CA-only, checked on the server.
--
-- Only vouchers on ledgers Tally already has are pushed; new ledgers (masters) are made in Tally.

-- +goose Up
CREATE TABLE tally_pushes (
    id              bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    firm_id         bigint      NOT NULL REFERENCES firms (id),
    company_id      bigint      NOT NULL REFERENCES companies (id),
    finding_id      bigint      REFERENCES findings (id), -- the finding it corrects, if any
    voucher_type    text        NOT NULL CHECK (voucher_type IN ('Journal', 'Purchase', 'Sales', 'Payment', 'Receipt',
                                                                  'Contra', 'Debit Note', 'Credit Note')),
    voucher_date    date        NOT NULL,
    reference       text        NOT NULL DEFAULT '',
    reference_date  date,
    party_ledger    text        NOT NULL DEFAULT '',
    narration       text        NOT NULL,
    status          text        NOT NULL DEFAULT 'proposed'
                                CHECK (status IN ('proposed', 'approved', 'pushed', 'confirmed', 'discarded')),
    proposed_by     bigint      NOT NULL REFERENCES users (id),
    proposed_at     timestamptz NOT NULL DEFAULT now(),
    approved_by     bigint      REFERENCES users (id),
    approved_at     timestamptz,
    tally_master_id bigint,     -- the voucher Tally made (its master ID)
    voucher_guid    text,       -- the same voucher, found again in the pulled books
    sync_id         bigint      REFERENCES tally_syncs (id), -- the pull that found it
    rerun_id        bigint      REFERENCES recon_runs (id)   -- the reconciliation run after it
);
CREATE INDEX tally_pushes_company_idx ON tally_pushes (company_id, proposed_at);

-- Ledger lines, signed as Tally signs them: debits negative, credits positive.
CREATE TABLE tally_push_lines (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    push_id      bigint NOT NULL REFERENCES tally_pushes (id),
    position     integer NOT NULL,
    ledger_name  text   NOT NULL,
    amount_paise bigint NOT NULL CHECK (amount_paise <> 0),
    UNIQUE (push_id, position)
);

-- Every attempt to push, with what was sent and Tally's answer. Never changed.
CREATE TABLE tally_push_log (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    firm_id    bigint      NOT NULL REFERENCES firms (id),
    push_id    bigint      NOT NULL REFERENCES tally_pushes (id),
    user_id    bigint      NOT NULL REFERENCES users (id),
    at         timestamptz NOT NULL DEFAULT now(),
    request    text        NOT NULL,
    outcome    text        NOT NULL CHECK (outcome IN ('created', 'refused', 'failed')),
    reply      text        NOT NULL -- Tally's answer in words, or why it was not reached
);
CREATE INDEX tally_push_log_push_idx ON tally_push_log (push_id);

GRANT SELECT, INSERT, UPDATE ON tally_pushes TO ca_runtime;
GRANT SELECT, INSERT ON tally_push_lines, tally_push_log TO ca_runtime;

-- +goose Down
DROP TABLE tally_push_log;
DROP TABLE tally_push_lines;
DROP TABLE tally_pushes;
