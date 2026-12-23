# Progress

## Current step

Step 3 of 6: Spec 1, company onboarding and form decision. Plan approved 2026-12-23, built as
five PRs in order: 3a company details, 3b onboarding questions, 3c which forms apply (rules),
3d due dates, calendar and backlog, 3e required documents. 3a and 3b are merged (PRs #4, #5);
3c and 3d are merged (PRs #6, #7); 3e is next. Step 2's real-Tally pull and CA check are still open.

## Done

Code exists and its tests pass (`go test ./...` and `npm run test:e2e`, locally and in CI).

- 2026-12-22 Step 1 foundation: config, money (int64 paise), login and roles, audit log, React shell
- 2026-12-23 Restricted database role (PR #2): server runs as `ca_server`, cannot change audit rows
- 2026-12-23 Step 2 first slice (PR #3): Tally pull, GSTR-1 from books vs filed, findings screen
- 2026-12-23 3a company details (PR #4): plan 1.2 fields, field checks, missing list, audited
- 2026-12-23 3b onboarding questions (PR #5): sections A to H as JSON, server-side conditions,
  answers saved on change and checked by type, audited
- 2026-12-23 3c which forms apply (PR #6): 45 forms, 7 thresholds, 34 rules (1.4) each with a
  passing and failing test; five 1.8 profiles get exactly their forms; "cannot decide" with reasons
- 2026-12-23 3d due dates, calendar and backlog (PR #7): 47 due-date rules as data (23 with the
  plan's dates, 24 stored without a value), extensions, forms already filed with acknowledgement
  numbers (audited); calendar per company and GSTIN by filing frequency; backlog before the
  onboarding month; all five profiles pass the September case; Calendar tab with "Record filing"

## In progress

- From step 2: Tally XML is hand-written (needs one real TallyPrime pull); GSTR-1 mapping, match
  rules and GST state codes need a CA check; Windows service install not tried
- Every rule and threshold is "needs CA check"; the five profiles' expected forms were worked out
  from the rules and need a CA's confirmation

## Next steps

1. **Exact next step:** 3e on branch `spec1/documents`: the required document list (1.6) as
   data, tied to the answers and forms; "only if not in Tally" items left out for Tally users;
   tests for the five profiles
2. Tell the developer Spec 1 is done; then a round of unit testing (developer's request)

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
- 3b: facts already in the details are not asked again; "10 or more employees" comes from the count
- 3c: CIN is required for companies (and until the entity type is answered), an LLPIN for an
  LLP, neither for a partnership or proprietorship (developer left it to Claude)
- 3c: question set v2 adds "Does it pay MAT?", which 1.4 needs and 1.3 does not ask
- 3c: a rule applies when its condition is true; it "cannot decide" when false or not evaluable
  while a question it reads is unanswered (followed back through hidden questions) or a
  threshold has no value; otherwise it does not apply
- 3d: the calendar lists what is due in the current financial year (including last year's annual
  returns); backlog = due before the onboarding month and not recorded as filed; AOC-4 and MGT-7
  use "Date of the last AGM" only when that AGM was after the year ended

## Open questions

- For you or a CA: values the plan does not give (due dates: DIR-3 KYC, ADT-1, MGT-8, PMT-06,
  GSTR-6, ITC-04, LUT, CSR-2, CRA-2/4, Forms 131, 145/146, 165, 67, POSH, labour returns, PT/LWF;
  QRMP 22nd/24th states; the date new income-tax form numbers start)
- For you or a CA: plan 1.4 covers only company forms for income tax and company law. LLPs,
  partnerships and proprietorships need others (e.g. their ITR and LLP annual filings), which are
  not in the plan, so none are shown for them [NEEDS CLARIFICATION]
- For you or a CA: the choices for "tax regime" (now: normal, concessional, not sure)
- For you or a CA: confirm the five profiles' expected results (3c forms; 3d calendars next)
- For you: a portal GSTR-1 JSON with invented values; is one Tally company per GSTIN right?
