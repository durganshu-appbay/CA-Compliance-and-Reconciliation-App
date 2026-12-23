# Progress

## Current step

Step 2 of 6: first slice, end to end (test company, Tally pull, GSTR-1 against the filed return,
findings on a basic review screen). Built and tested on branch `slice/gstr1`; PR open, not merged.

## Done

Code exists and its tests pass (`go test ./...` and `npm run test:e2e`, locally; CI for step 1).

- 2026-12-22 Step 1 foundation: config, money (int64 paise), login and roles, audit log, React shell
- 2026-12-23 Step 1 merged (PR #1); restricted database role merged (PR #2): server runs as
  `ca_server`, cannot change or delete audit rows (tested)
- 2026-12-23 Migration 00003: GSTINs, Tally pulls, vouchers, filed returns, runs, findings
  (evidence tables are SELECT and INSERT only for the server)
- 2026-12-23 `create-company` (GSTIN must contain the PAN); companies limited to the user's firm
- 2026-12-23 Tally pull of ledgers and sales vouchers into a snapshot, audited
- 2026-12-23 GSTR-1 from books (B2B; unregistered by place of supply and rate) and filed GSTR-1
  parser (B2B, B2CS + B2CL); amounts read as text into paise
- 2026-12-23 Reconciliation: clean April gives zero differences; planted May finds all 10
  (3 planted differences and their effect on fields and month totals); "differs by", both values
- 2026-12-23 API and screens: companies, pull, upload, reconcile, findings table; Playwright
  test covers the whole flow for both months

## In progress

- Branch `slice/gstr1`: PR open; CI (now with Playwright) not yet run on it
- Tally request and reply formats are hand-written: not yet checked against a real TallyPrime
- Windows service install not tried (needs admin; the installer must also run `db/setup-roles.sql`)

## Next steps

1. **Exact next step:** get CI green on the `slice/gstr1` PR, then you review and merge
2. One real TallyPrime pull of the test company (you or the tester), fixing the XML if it differs
3. A CA checks the GSTR-1 mapping, match rules and the GST state code list ("needs CA check")
4. Then step 3: Spec 1, company onboarding and form decision (plan first, for approval)

## Decisions

- Workflow is this repo's CLAUDE.md and `docs/plan.md`; the parent `my-app` template does not apply
- Code repo is `durganshu-appbay/...`; the original upstream repo is no longer used
- Multi-firm: `firm_id` on client data; offline mode is one firm. No sign-up; CLI creates users
- Money in JSON is integer paise; TypeScript formats it by splitting digits
- Two database logins: owner for migrations, `ca_server` for the server
- golangci-lint (with gofmt) and oxlint; CI builds on Windows and Linux; LF line endings
- Step 2 S1: Tally tests replay hand-written replies (`tallytest`); real-Tally check still needed
- Step 2 S2/S3: B2B invoice by invoice; unregistered sales as B2CS + B2CL together by place of
  supply and rate, so no B2CL threshold is needed
- Step 2 S5/S6: exact to the paisa; B2B paired by customer GSTIN and invoice number (case and
  spaces ignored). A different date is reported as a difference, not as two unmatched invoices
- GST rate of an unregistered sale comes from the voucher's tax ledgers; a voucher with no single
  rate or no place of supply is listed as "not compared — check by hand", never guessed
- Cancelled Tally vouchers are not stored; one Tally company is assumed to hold one GSTIN's books
- Filed-return sections other than B2B, B2CS and B2CL are listed as not compared
- TanStack Table v9 (current release); `tools/e2eserver` starts a throwaway app for Playwright

## Open questions

- For you: a portal GSTR-1 JSON with invented values, to confirm the parser (S4)
- For you or a CA: which CA will check the GSTR-1 mapping, match rules and state codes, and when?
- For you: is one Tally company per GSTIN right for your clients? (affects multi-GSTIN companies)
