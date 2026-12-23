# Progress

## Current step

Step 1 of 6: shared foundation (repo, Go server, PostgreSQL, login, data model, React shell).
Merged into `main` (PR #1, 2026-12-23). The follow-ups under Next steps finish step 1.

## Done

Code exists and its tests pass (`go test ./...`, locally and in CI on Linux).

- 2026-12-22 Config from `CA_*` environment variables, offline and web modes (`internal/platform/config`)
- 2026-12-22 Money as whole paise in int64, parse and Indian-grouped format (`internal/platform/money`)
- 2026-12-22 First migration: firms, users, sessions, minimal companies, audit log; migrates up, down and up again
- 2026-12-22 Audit log is append-only: a trigger blocks UPDATE, DELETE and TRUNCATE
- 2026-12-22 Audit writer records user, time, old and new values (`internal/platform/audit`)
- 2026-12-22 Login: argon2id passwords, hashed session tokens, expiry, logout, all audited (`internal/platform/auth`)
- 2026-12-22 Server-side role check: CA allowed, trainee 403, no session 401
- 2026-12-22 HTTP API `/api/login`, `/api/logout`, `/api/me`, `/healthz`, and serving the React build (`internal/server`)

## In progress

On `main`, working but not fully verified:

- React shell (login page, layout, sign-out): builds and lints, no automated tests yet
- `cmd/server`: run, migrate, create-user and service commands; builds for Windows and Linux;
  run and create-user checked by hand, Windows service install not tried (needs admin)
- CI: Linux tests, lint and build pass. The Windows build job has never run: GitHub found no
  Windows runner (2026-12-23), so it was merged without that check

## Next steps

1. Get the Windows CI job to run (re-run it; if no runner again, check Actions billing/limits)
2. Add a restricted database role for the app (INSERT and SELECT only on `audit_log`)
3. Install and start the Windows service from an admin shell and check it serves the app
4. Check the login page and shell in a browser
5. Plan step 2 (first slice: test company, Tally pull, GSTR-1 against the filed return)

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

## Open questions

- For you: OK to add the restricted database role (next step 2) before step 2 of the build order?
- For you or a CA: which CA will check tax rules and mappings, and from when? (needed from step 2)
