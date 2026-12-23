# Progress

## Current step

Step 3 of 6: Spec 1, company onboarding and form decision. Plan approved 2026-12-23, built as
five PRs in order: 3a company details, 3b onboarding questions, 3c which forms apply (rules),
3d due dates, calendar and backlog, 3e required documents. 3a is merged (PR #4); 3b is built on
`spec1/questions` with its PR open.
Step 2 is merged; its real-Tally pull and CA check are still open (see In progress).

## Done

Code exists and its tests pass (`go test ./...` and `npm run test:e2e`, locally and in CI).

- 2026-12-22 Step 1 foundation: config, money (int64 paise), login and roles, audit log, React shell
- 2026-12-23 Restricted database role (PR #2): server runs as `ca_server`, cannot change audit rows
- 2026-12-23 Step 2 first slice (PR #3): companies, Tally pull of sales vouchers, GSTR-1 from
  books and filed GSTR-1 parser, reconciliation (clean month zero differences, planted month all
  10 found), API, findings screen, Playwright test of the whole flow
- 2026-12-23 3a company details (plan 1.2): migration 00004, create and edit screens, field checks
  by the server shown next to each field, list of missing required details, stale edits refused,
  GSTINs added but never removed, audited; Go and Playwright tests; merged (PR #4)
- 2026-12-23 3b onboarding questions (plan 1.3, A to H): question set v1 as JSON (migration 00005),
  showIf conditions in expr checked against known keys, server decides what shows, answers saved
  on change and checked by type (money rupees text to paise), hidden answers refused, audited;
  Questions tab; Go and Playwright tests

## In progress

- 3b on `spec1/questions`: PR open, waiting for CI and your go-ahead to merge
- Not asked in 3b because the details hold them: incorporation date, GSTIN count and frequency;
  "10 or more employees" is derived from the count. Forms already filed (H) move to 3d
- TAN, GSTINs and PF/ESIC/PT/LWF are not yet in the missing list: 3c adds them, using the answers
- CIN is not required for LLPs, partnerships and proprietorships; the field accepts an LLPIN and
  the missing list will use the entity type from 3b [NEEDS CLARIFICATION: plan 1.2 says CIN is
  always required]
- From step 2: Tally XML is hand-written (needs one real TallyPrime pull); GSTR-1 mapping, match
  rules and GST state codes need a CA check; Windows service install not tried

## Next steps

1. **Exact next step:** get CI green on the 3b PR and merge it once you agree
2. 3c forms catalogue (old and new numbers), thresholds as data, one expr rule per 1.4 row with a
   passing and failing test
3. 3d due-date rules and extensions as data; calendar and backlog (the September case)
4. 3e required document list (1.6)

## Decisions

- Workflow is this repo's CLAUDE.md and `docs/plan.md`; the parent `my-app` template does not apply
- Code repo is `durganshu-appbay/...`; the original upstream repo is no longer used
- Multi-firm: `firm_id` on client data; offline mode is one firm. No sign-up; CLI creates users
- Money in JSON is integer paise; TypeScript formats it by splitting digits
- Two database logins: owner for migrations, `ca_server` for the server
- golangci-lint (with gofmt) and oxlint; CI builds on Windows and Linux; LF line endings
- Step 2: Tally tests replay hand-written replies; B2B invoice by invoice, unregistered sales as
  B2CS + B2CL by place of supply and rate; exact to the paisa; nothing guessed, unclear items noted
- Step 3 O1: a threshold or due date the plan does not give is stored without a value and shows
  as "cannot decide: value not yet entered" until a CA supplies it (one migration per value)
- Step 3 O2: rules and thresholds change only through migrations reviewed in a PR
- Step 3 O3: all roles enter company details and answers; approving forms stays CA-only (Spec 3)
- Step 3 O4: the server decides which questions show; conditions live only in Go
- Step 3 O5: monthly re-check and alerts wait for step 4 (needs payroll and export data); the form
  list is re-evaluated whenever an answer changes
- Step 3 O6: document list only; upload and encrypted storage get their own plan after 3e
- Step 3 O7: `create-company` stays for scripts and tests; screens are the normal way
- Step 3 O8: `expr-lang/expr` added for rules (in the plan); nothing else new

## Open questions

- For you or a CA: values the plan does not give (thresholds: small company, CSR, tax audit,
  cost audit sectors, PT and LWF states, contract labour, MSME, MAT; due dates: DIR-3 KYC, ADT-1,
  MGT-8, PMT-06, GSTR-6, ITC-04, LUT, CSR-2, CRA-2/4, Forms 131, 145/146, 165, 67, POSH, labour
  returns, PT/LWF; QRMP 22nd/24th states; the date new income-tax form numbers start)
- For you or a CA: confirm the expected results for the five test company profiles (3c, 3d)
- For you: a portal GSTR-1 JSON with invented values, to confirm the step 2 parser
- For you: is one Tally company per GSTIN right for your clients?
