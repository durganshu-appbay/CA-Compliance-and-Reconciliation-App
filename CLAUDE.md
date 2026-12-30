# CA Compliance and Reconciliation App

Helps Indian CA firms decide which compliance forms a company must file, prepare them from
Tally data, reconcile the books against what was filed, and review the results.

The full plan is in `docs/plan.md`. Before starting a task, read "Shared foundation" and the
section for the spec you are working on. If the code and the plan disagree, say so; don't
silently pick one.

## Status

Step 1 (shared foundation) is in progress. Update this file when a command, folder or decision
below becomes real or changes.

The code repo is `github.com/durganshu-appbay/CA-Compliance-and-Reconciliation-App` (`origin`).

## Progress

@docs/progress.md

- Update docs/progress.md at the end of every task, in the same commit.
- Keep it under 80 lines. Shorten old Done items instead of letting it grow.
- If it disagrees with the code, trust the code and fix the file.

## Decisions (step 1, approved 2026-12-22)

- This file and `docs/plan.md` are the workflow. The template CLAUDE.md and `specs/` setup in
  the parent `my-app` folder do not apply to this repo.
- Multi-firm: every client-data table has a `firm_id`. Offline mode is a single firm.
- Step 1 data model: firms, users, sessions, audit log, and a minimal `companies` table.
  GSTINs, vouchers and partitioning come in step 2.
- No public sign-up. The first user is created with `server create-user`.
- Money in JSON is an integer number of paise. TypeScript formats it by splitting digits, never
  by dividing.
- Tauri, River, the LLM client and Playwright are not in step 1.
- Lint: golangci-lint (Go) and oxlint (web, the Vite template's default). No frontend
  unit-test framework yet.
- CI: GitHub Actions, build on Windows and Linux, tests and lint on Linux.
- Local development: Go and PostgreSQL 17 installed natively (no Docker).

## Specs and build order

One developer works on this, directing Claude. Ignore the owner names and the parallel
timeline in the plan. Build in this order:

1. Shared foundation: repo, Go server, PostgreSQL, login, data model, React shell
2. First slice, end to end: one test company, Tally pull, GSTR-1 against the filed return,
   findings shown on a basic review screen
3. Spec 1: company onboarding and form decision
4. Spec 2: remaining form preparation, reconciliation and Tally push
5. Spec 3: full CA review dashboard and risk flags
6. Spec 4: reporting dashboards

Work on one step at a time. Don't start a later step, or build ahead for it, unless asked.

## Rules that must never be broken

1. **Money is whole paise in `int64`.** Never use floating point, in Go, SQL or TypeScript.
2. **Code calculates, the LLM does not.** The LLM never calculates amounts, compares values or
   decides findings. It only suggests label matches and field mappings, or reads text.
3. **Mask before calling the LLM.** Remove PAN, GSTIN, names and amounts. All LLM calls go
   through one shared client that does the masking; never call the model directly.
4. **In offline mode, client data stays on the office network.** The masked LLM snippet is the
   only exception. Do not add telemetry, crash reporting or CDN assets.
5. **No client data in logs, test fixtures or commits.** Use invented companies.
6. **Tax thresholds, rates and due dates are data, not code.** Store them in PostgreSQL with
   effective dates. Never fill in one from memory: if it is not in the plan, ask. They are read only
   through `internal/compliance` (the value in force on the date); firms change values on the Compliance
   values page, rule logic only by migration.
7. **Only the CA role approves forms and Tally pushes.** Enforce this on the server, not just in the UI.
8. **Tally pushes need** CA approval, a preview, a reference tag, a log entry, and a re-pull to confirm.
9. **The audit log is append-only.** Record user, time, old value and new value.
10. **Findings say "differs by X", never "wrong".** Show both values and their sources.
11. **Leave unknown form fields blank and highlighted.** Never guess a value.

## Stack

- Backend: Go, chi, PostgreSQL 17, pgx, sqlc, goose, River, slog
- Frontend: React, TypeScript, Vite, shadcn/ui, TanStack Query and Table, React Hook Form, Zod
- Windows: Tauri 2, kardianos/service
- LLM: Gemma 4 on vLLM through its OpenAI-compatible API

Ask before adding a dependency that is not in `docs/plan.md`.

One codebase serves both modes: the offline Windows app and the cloud web app. Keep differences
behind configuration or interfaces. Everything must build for Windows and Linux.

## Layout

Built so far: `cmd/server`, `cmd/tally-connector`, `internal/connector` (web-mode Tally relay), `internal/platform/{config,database,dbgen,auth,audit,money,llm,secret}`, `internal/llmsettings` (AI model settings),
`internal/server`, `internal/companies`, `internal/tally` (link, sync, books), `internal/forms/gstr1`,
`internal/recon` (GSTR-1, GSTR-2B, GSTR-3B, backward check), `internal/liability`, `internal/tds`, `internal/payroll` (ECR, ESIC), `internal/push` (Tally push), `internal/compliance` (compliance values), `internal/annual` (ITR-6 vs trial balance), `internal/onboarding` (questions), `internal/documents` (uploads),
`internal/portal` (portal downloads and the ITR read on upload), `internal/books` (books loader), `internal/forms/{gstr3b,prepare}`,
`tools/e2eserver`, `tools/tallyrecord`, `db/`, `web/` (with `web/e2e`). The rest is proposed.

```
cmd/server/           Go server (Windows service or Linux container)
internal/server/      HTTP routes: JSON API under /api, React app for everything else
internal/companies/   Client companies: create, details (plan 1.2), field checks
internal/platform/dbgen/  sqlc output; do not edit by hand
internal/tally/tallytest/ Fake TallyPrime replaying internal/tally/testdata (tests only)
tools/e2eserver/      Throwaway database + fake Tally + app, for Playwright (development only)
tools/tallyrecord/    Records TallyPrime's replies as test data; only the invented test company
web/e2e/              Playwright tests
cmd/tally-connector/  Small Windows service for web mode: relays the app's Tally requests (internal/connector)
internal/platform/    Shared: database, auth, audit log, LLM client, money
internal/onboarding/  Spec 1: onboarding questions (JSON tree in question_sets, expr conditions)
internal/documents/   Spec 1: uploaded document files (Store interface; local folder only for now)
internal/portal/      Spec 2: reads GSTR-2B, filed GSTR-1/3B and Form 26AS/168 when uploaded (Portal data tab);
                      GSTR-3B figures checked by a person; .csi TAN check; what the portals said
internal/tally/       Spec 2: pull and push
internal/forms/       Spec 2: form preparation (fields with sources; prepare stores them; Returns tab)
internal/books/       Spec 2: loads the synced books for a period, for forms and reconciliation
internal/recon/       Spec 2: reconciliation (pairs, finding states, forward check)
internal/liability/   Spec 2: liability ledger (GST set-off, TDS, carry-forward, interest)
internal/tds/         Spec 2: Form 140 (old 26Q), FVU check, TDS rate check, Form 168 reconciliation
internal/payroll/     Spec 2: salary register template, EPF ECR and ESIC file (or the portal's template, matched once)
internal/push/        Spec 2: push to Tally (CA approval, preview, tag, log, re-pull, re-run)
internal/annual/       Spec 2: annual forms against the books (ITR-6 now)
internal/compliance/   Compliance values: dated versions per firm, the one in force on a date (Settings page)
internal/review/      Spec 3
internal/reports/     Spec 4
db/migrations/        goose migrations
db/queries/           sqlc queries
web/                  React app
desktop/              Tauri shell
docs/plan.md          The full plan
```

## Commands

Settings are environment variables: `CA_DATABASE_URL` (required; the `ca_server` login),
`CA_MIGRATE_DATABASE_URL` (required; the table owner, used only for migrations), `CA_MODE`
(`offline` or `web`, default `offline`), `CA_LISTEN_ADDR` (default `:8080`), `CA_SESSION_TTL`
(default `12h`), `CA_TALLY_URL` (default `http://localhost:9000`), `CA_TALLY_SYNC_EVERY` (optional,
such as `6h`: a River job syncs every linked company's changes; off when unset), `CA_DOCUMENTS_DIR` (required by the
server: an absolute folder outside the repo for uploaded documents; see `docs/documents.md`), `CA_FVU_DIR` (optional: the folder
of the government's TDS_STANDALONE_FVU_1.2.jar; Java on PATH; FVU tests run only when it is set).
In web mode the server reaches Tally only through each firm's `tally-connector`, which reads
`CA_APP_URL` (https://), `CA_CONNECTOR_TOKEN` and `CA_TALLY_URL`. `CA_LLM_URL` (optional; the
vLLM server; off when unset), `CA_LLM_MODEL` (required with it) and `CA_LLM_API_KEY` are the server's model, used
by a firm with nothing saved on Settings, AI model (admin only; `internal/llmsettings`); every call goes
through `internal/platform/llm`, which masks first. `CA_SECRET_KEY` (optional; 32 random bytes in
base64, such as `openssl rand -base64 32`) encrypts a firm's saved API key; without it a key cannot
be saved. Keep it outside the database and back it up: a changed key makes saved keys unreadable.
Database tests need `CA_TEST_DATABASE_URL`: the owner role (CREATEDB, member of `ca_runtime`),
connected to any database. Each test package creates and drops its own `ca_test_*` database and
runs as `ca_runtime`, like the server. Tests fail, not skip, if it is unset.

Database roles are created once per PostgreSQL install by `db/setup-roles.sql` (run as a
superuser; see the file). Every migration that adds a table must grant it to `ca_runtime`; River's tables are made by
River's own migrator, run after goose, which grants them too;
`audit_log` gets SELECT and INSERT only.

On the developer PC these are set by `. $env:USERPROFILE\.ca-compliance-dev\env.ps1` (PowerShell).
That folder also holds the local PostgreSQL passwords; it is outside the repo.

| Task | Command (repo root unless noted) |
| --- | --- |
| Create DB roles (once) | `psql -U postgres -v owner=ca_app -v server_password=... -f db/setup-roles.sql` |
| Test (all Go) | `go test ./...` |
| Test one package | `go test ./internal/platform/auth/` |
| Lint Go | `golangci-lint run ./...` |
| Regenerate sqlc | `sqlc generate` (after editing `db/queries` or `db/migrations`) |
| Migrate | `go run ./cmd/server migrate up` / `migrate down` (the server also migrates on start) |
| Create a user | `go run ./cmd/server create-user -firm "Firm" -email a@b.test -name "Name" -role ca` (password on stdin) |
| Connector token (web mode) | `go run ./cmd/server create-connector-token -firm "Firm" -name "Office PC"` (printed once) |
| Tally connector | `go build -o bin/ ./cmd/tally-connector`; on the Tally PC `bin\tally-connector.exe service install`, then `service start` |
| Create a company | `go run ./cmd/server create-company -firm "Firm" -name "X Pvt Ltd" -pan AAAAA9999A -gstin 27AAAAA9999A1Z5` |
| Run server | `go run ./cmd/server` (serves `web/dist` as built at compile time) |
| Make GSTR-3B test PDFs | `node scripts/make-gstr3b-pdfs.mjs` in `web/` (invented figures; writes `internal/portal/gstr3b/testdata`) |
| Record Tally test data | `go run ./tools/tallyrecord -state base` (TallyPrime open with only the invented test company; see `internal/tally/tallytest`) |
| End-to-end tests | `npm run build`, then `npm run test:e2e` in `web/` (needs `CA_TEST_DATABASE_URL`; first time: `npx playwright install chromium`) |
| Web dev server | `npm run dev` in `web/` (proxies `/api` to `:8080`) |
| Web build / lint | `npm run build` / `npm run lint` in `web/` |
| Build server | `go build -o bin/ ./cmd/server` (build `web/` first to include the app) |
| Windows service | `bin\server.exe service install` (copies the shell's `CA_*` variables), then `service start` |

## Working practice

- For anything larger than a small fix, propose a plan and wait for approval before coding.
- Use a short-lived branch per task, such as `spec2/tally-pull`. Merge to `main` only when tests
  pass and the developer has approved.
- Every tax rule needs a passing and a failing test. Every match pair and form needs tests,
  including clean data that must produce zero findings.
- Run the tests before saying a task is done, and report any failures.
- Never edit a migration that has been merged; add a new one.
- Support both old and new income-tax form numbers (for example 26Q and Form 140).
- Mark tax rules and form mappings as "needs CA check" until a CA has confirmed them.
