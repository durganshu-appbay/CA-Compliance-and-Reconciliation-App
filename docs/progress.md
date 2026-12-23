# Progress

## Current step

Step 1 of 6: shared foundation (repo, Go server, PostgreSQL, login, data model, React shell).
The code is merged into `main` (PR #1, 2026-12-23). Step 1 is finished once the follow-ups
under Next steps are done.

## Done

Code exists and its tests pass (`go test ./...`, locally and in CI).

- 2026-12-22 Config from `CA_*` environment variables, offline and web modes (`internal/platform/config`)
- 2026-12-22 Money as whole paise in int64, parse and Indian-grouped format (`internal/platform/money`)
- 2026-12-22 First migration: firms, users, sessions, minimal companies, audit log; migrates up, down and up again
- 2026-12-22 Audit log is append-only: a trigger blocks UPDATE, DELETE and TRUNCATE
- 2026-12-22 Audit writer records user, time, old and new values (`internal/platform/audit`)
- 2026-12-22 Login: argon2id passwords, hashed session tokens, expiry, logout, all audited (`internal/platform/auth`)
- 2026-12-22 Server-side role check: CA allowed, trainee 403, no session 401
- 2026-12-22 HTTP API `/api/login`, `/api/logout`, `/api/me`, `/healthz`, and serving the React build (`internal/server`)
- 2026-12-23 CI green on PR #1: Linux tests and lint, builds on Linux and Windows
- 2026-12-23 Step 1 merged into `main` (PR #1)

## In progress

On `main`, working but not fully verified:

- React shell (login page, layout, sign-out): builds and lints, no automated tests;
  not yet checked in a browser by you
- `cmd/server`: run and create-user checked by hand; `service install` not tried (needs admin)
- Audit log: the app connects as the table owner, so it could still drop the append-only trigger

## Next steps

1. **Exact next step:** propose a plan for a restricted database role and get approval.
   The idea: migrations keep running as the owner (`ca_app`); the server connects as a new
   runtime role that has only INSERT and SELECT on `audit_log` and cannot alter tables or
   triggers; a test proves the runtime role cannot change or delete audit rows. Work on a
   new branch, e.g. `foundation/db-roles`
2. Install and start the Windows service from an admin shell and check it serves the app
3. Check the login page and shell in a browser
4. Plan step 2 (first slice: test company, Tally pull, GSTR-1 against the filed return)

## Decisions

- Workflow is this repo's CLAUDE.md and `docs/plan.md`; the parent `my-app` template does not apply
- Code repo is `durganshu-appbay/...`; the original upstream repo is no longer used
- Multi-firm: `firm_id` on every client-data table, so one web database can hold many firms
- Step 1 data model kept minimal; GSTINs, vouchers and partitioning wait for step 2
- No sign-up page; the first user is created with `server create-user`
- Money in JSON is integer paise; TypeScript formatter deferred until a screen shows money
- Tauri, River, the LLM client and Playwright are not in step 1
- golangci-lint for Go; oxlint for web (Vite's default, works with TypeScript 7; ESLint dropped)
- CI builds on Windows and Linux, runs tests and lint on Linux
- Go and PostgreSQL 17 installed natively for development, no Docker
- Server runs migrations on start, so the offline app upgrades itself
- `@hookform/resolvers` and `cn` (shadcn's helper) added beyond the plan's list
- PR #1 merged before its Windows build ran (no GitHub runner); the re-run later passed

## Open questions

- For you: OK to add the restricted database role (Next steps 1) before step 2 of the build order?
- For you or a CA: which CA will check tax rules and mappings, and from when? (needed from step 2)
