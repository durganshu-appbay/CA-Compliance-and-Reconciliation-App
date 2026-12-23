# Progress

## Current step

Step 1 of 6 (shared foundation) is merged into `main` (PR #1). Its last change, the restricted
database role, is on `foundation/db-roles`. Step 2 (first slice, GSTR-1) is approved and starts
after that is merged.

## Done

Code exists and its tests pass (`go test ./...`, locally and in CI).

- 2026-12-22 Config, money (int64 paise), first migration (firms, users, sessions, companies, audit log)
- 2026-12-22 Audit log append-only by trigger; audit writer records user, time, old and new values
- 2026-12-22 Login (argon2id, hashed session tokens, expiry, logout, audited) and server-side role check
- 2026-12-22 HTTP API `/api/login`, `/api/logout`, `/api/me`, `/healthz`, serving the React build
- 2026-12-23 Step 1 merged into `main` (PR #1); CI green on Linux and Windows
- 2026-12-23 Restricted database role: server logs in as `ca_server` (`ca_runtime` permissions),
  migrations run as the owner; `ca_runtime` cannot change, delete or truncate audit rows, or
  drop or disable the trigger (tested). All tests now run as `ca_runtime`

## In progress

- Branch `foundation/db-roles`: restricted role done and tested locally; needs PR, CI and merge
- On `main`, not fully verified: React shell has no automated tests and has not been checked in
  a browser by you; `service install` not tried (needs admin; the installer must also run
  `db/setup-roles.sql`)

## Next steps

1. **Exact next step:** open the PR for `foundation/db-roles`, get CI green, merge
2. Step 2 on branch `slice/gstr1`: migration `00003` (GSTINs, Tally masters and vouchers, filed
   returns, reconciliation runs, findings) and `server create-company` for the invented test company
3. Tally pull (`internal/tally`) tested against saved Tally replies from a fake server
4. Filed GSTR-1 upload and parse; GSTR-1 from vouchers; reconciliation and findings
5. Findings screen and one Playwright test for the whole flow

## Decisions

- Workflow is this repo's CLAUDE.md and `docs/plan.md`; the parent `my-app` template does not apply
- Code repo is `durganshu-appbay/...`; the original upstream repo is no longer used
- Multi-firm: `firm_id` on every client-data table; offline mode is one firm
- No sign-up page; the first user is created with `server create-user`
- Money in JSON is integer paise; the TypeScript formatter comes with step 2's findings screen
- golangci-lint for Go; oxlint for web (Vite's default, works with TypeScript 7)
- CI builds on Windows and Linux, runs tests and lint on Linux
- Go and PostgreSQL 17 installed natively for development, no Docker
- Server runs migrations on start, so the offline app upgrades itself
- Two database logins: owner for migrations, `ca_server` for the server (protects the audit log)
- Step 2, S1: Tally tests use saved replies (hand-written, "needs real-Tally check"); one real
  TallyPrime pull of the test company by you or the tester
- Step 2, S2/S3: B2B invoice by invoice; unregistered sales compared as B2CS + B2CL together per
  place of supply and rate, so no B2CL threshold is needed
- Step 2, S4: filed GSTR-1 parser from the published format, "needs CA check" until a sample is seen
- Step 2, S5/S6: exact match in paise; B2B paired by customer GSTIN, invoice number (case and
  spaces ignored) and date; match rules "needs CA check"

## Open questions

- For you: a portal GSTR-1 JSON sample with invented values, to confirm the parser (S4)
- For you or a CA: which CA will check the GSTR-1 mapping and match rules, and from when?
