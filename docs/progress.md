# Progress

## Current step

Step 3 of 6 (Spec 1) is merged, with its UI work (PRs #4 to #12) and document uploads (PR #13).
Testing goes on; the CA checklist covers uploads (section 7).

## Done

Code exists and its tests pass (`go test ./...` and `npm run test:e2e`, locally and in CI).

- 2026-12-22 Step 1 foundation: config, money (int64 paise), login and roles, audit log, React shell
- 2026-12-23 Restricted database role (PR #2): server runs as `ca_server`, cannot change audit rows
- 2026-12-23 Step 2 first slice (PR #3): Tally pull, GSTR-1 from books vs filed, findings screen
- 2026-12-23 3a company details (PR #4): plan 1.2 fields, field checks, missing list, audited
- 2026-12-23 3b questions (PR #5): sections A to H as JSON, server-side conditions, saved, audited
- 2026-12-23 3c forms (PR #6): 45 forms, 7 thresholds, 34 rules, each with a pass and fail test
- 2026-12-23 3d calendar (PR #7): 47 due-date rules, extensions, filings, backlog before onboarding
- 2026-12-23 3e documents (PR #8): 38 documents of 1.6 as data, with conditions over the answers
- Spec 1 "done when" (1.8): five profiles give their forms, calendar, backlog, documents (Go tests)
- 2026-12-23 UI (PRs #9 to #12): theme, sidebar shell with URLs, onboarding Save with follow-ups
  shown before it, typed dates, calendar sorting and filters, read-only Details with Edit
- 2026-12-23 Document uploads (PR #13): migration 00009, files in CA_DOCUMENTS_DIR
  behind a Store interface, type checked from content, 25 MB, replace/remove keep history, audited
- 2026-12-23 Fix (PR #14): a PAN the firm already has gives a field error, not 500
- 2026-12-23 Fix (`fix/duplicate-gstin`): a GSTIN listed twice in a new company gives a field error

## In progress

- From step 2: Tally XML is hand-written (needs one real TallyPrime pull); GSTR-1 mapping, match
  rules and GST state codes need a CA check; Windows service install not tried
- Every rule, threshold, due date and document condition is "needs CA check"
- CA checklist was updated from the code, not walked through in the app; counts may be off

## Next steps

1. **Exact next step:** the developer goes on testing Spec 1 with the CA checklist on the real
   server (build `web`, `go run ./cmd/server`, http://localhost:8080)
2. add document encryption before any real client files are uploaded
3. Fix what the testing finds; a CA confirms the rules, due dates, documents and five profiles
4. Then step 4 (plan first, for approval): Spec 2's remaining forms, reconciliation, Tally push

## Decisions

- Workflow is this repo's CLAUDE.md and `docs/plan.md`; the parent `my-app` template does not apply
- Code repo is `durganshu-appbay/...`; the original upstream repo is no longer used
- Multi-firm: `firm_id` on client data; offline mode is one firm. No sign-up; CLI creates users
- Money in JSON is integer paise; TypeScript formats it by splitting digits
- Two database logins: owner for migrations, `ca_server` for the server
- golangci-lint (with gofmt) and oxlint; CI builds on Windows and Linux; LF line endings
- Step 2: Tally tests replay hand-written replies; exact to the paisa; nothing guessed
- Step 3 O1–O8: missing values stored without a value ("cannot decide"); rules change only by
  migration; all roles onboard, only the CA approves (Spec 3); server decides which questions
  show; monthly re-check and alerts in step 4; documents list only (upload later); expr added
- 3b: facts already in the details are not asked again; forms already filed are recorded in 3d
- 3c: CIN for companies (and until the entity type is answered), LLPIN for LLPs, neither for
  partnerships and proprietorships; question set v2 adds "Does it pay MAT?"
- 3c: a rule applies when true; "cannot decide" when false or not evaluable while an input it
  reads is unknown (followed back through hidden questions); otherwise it does not apply
- 3d: the calendar lists what falls due in the current financial year; backlog = due before the
  onboarding month, not filed; AOC-4/MGT-7 use the last AGM only if held after the year ended
- 3e: "large companies (extra)" has no size test in the plan, so each extra document is tied to
  the fact that calls for it (several GSTINs, e-invoicing, several states, ERP software, etc.)
- UI U1–U6: own History-API router, local Inter, shadcn parts; UI maps "Still needed" labels
- UI fixes: answers wait for Save (replaces 3b's save on change); follow-ups via a preview route
  that saves nothing; dates typed DD-MM-YYYY (replaces U6); leaving unsaved Details asks first
- documents are stored unencrypted during development (differs from plan 1.7)
- Uploads: every role may upload, replace and remove; no CA_DOCUMENTS_DIR, no server; periods
  cover the last two financial years and open on the last completed month and year

## Open questions

- For you or a CA: due dates the plan does not give (PMT-06, GSTR-6, ITC-04, LUT, DIR-3 KYC, ADT-1,
  MGT-7A/8, AOC-4 variants, CSR-2, CRA-2/4, Forms 131, 145/146, 165, 67, 66, PT, LWF, labour
  returns, POSH), the QRMP GSTR-3B 22nd/24th states, when new income-tax numbers start
- For you or a CA: plan 1.4 covers only company income-tax and company-law forms; LLPs,
  partnerships and proprietorships need others, not in the plan [NEEDS CLARIFICATION]
- For you or a CA: the choices for "tax regime" (now: normal, concessional, not sure)
- For you: data the UI could use, not built: overdue and missing counts and team on the
  companies list; a field path for each "Still needed" item (the UI maps labels for now)
- For you: a portal GSTR-1 JSON with invented values; is one Tally company per GSTIN right?
