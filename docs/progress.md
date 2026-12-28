# Progress

## Current step

Step 4 of 6 (Spec 2): sub-step 4a, the full Tally pull, is merged (PR #16); `main` at 55ccb1b,
CI green, no open PRs. Step 3 (Spec 1) is merged (PRs #4 to #15); its testing goes on.

## Done

Code exists and its tests pass (`go test ./...` and `npm run test:e2e`, locally and in CI).

- 2026-12-22 Step 1 foundation: money in paise, login, roles, audit log; `ca_server` role (PR #2)
- 2026-12-23 Step 2 first slice (PR #3): Tally pull, GSTR-1 from books vs filed, findings screen
- 2026-12-23 Spec 1 (PRs #4 to #8): details, questions, 45 forms and 34 rules, 47 due-date rules,
  38 documents; "done when" (1.8) passes for five profiles
- 2026-12-23 UI (PRs #9 to #12); uploads (PR #13); duplicate PAN or GSTIN field errors (#14, #15)
- 2026-12-28 4a full Tally pull (PR #16):
  - link one Tally company per app company; full and changes sync per financial year; deleted
    vouchers found from the year's voucher list; old versions kept; every sync recorded
  - masters (groups, ledgers with GSTIN/PAN/GST rates, stock items), all vouchers with bill
    references and stock lines; trial balance by month and outstanding bills worked out from them
  - ledger categories: rules on Tally's group (data), a person chooses the rest; Books tab
  - GSTR-1 now reads the synced books; the step-2 pull is gone (its tables stay)
  - Tally test data recorded from TallyPrime 7.2 (Educational Mode) by `tools/tallyrecord`
  - scheduled sync: a River job syncs every linked company's changes when CA_TALLY_SYNC_EVERY is set

## In progress

- 4a not yet tried on the real server (`go run ./cmd/server` adds the new tables on start)
- Every rule, threshold, due date, document condition and ledger rule is "needs CA check"
- Spec 1 testing with the CA checklist on the real server; specimen files are outside the repo

## Next steps

1. **Exact next step:** on the real server, open a company's Books tab, link Test Softworks
   Pvt Ltd (TallyPrime open), run a full sync of 2026-27 and check the trial balance and bills
2. Enter one opening bill by hand in the test company, so opening bills can be read
3. Finish the Spec 1 checklist (section 7, uploads); add document encryption before real files
4. Then 4b: other-side uploads (GSTR-2B, Form 168, AIS) — plan first

## Decisions

- Workflow is this repo's CLAUDE.md and `docs/plan.md`; code repo is `durganshu-appbay/...`
- Multi-firm with `firm_id`; no sign-up; two database logins (owner migrates, `ca_server` runs)
- Money is integer paise in JSON; TypeScript formats it by splitting digits
- golangci-lint and oxlint; CI builds on Windows and Linux; LF line endings
- Spec 1: missing values are "cannot decide"; rules change only by migration; all roles onboard,
  only the CA approves; the server decides which questions show; a rule applies when true
- 3c-3e: CIN for companies, LLPIN for LLPs; calendar = current financial year; backlog = due
  before the onboarding month; extra documents tied to the fact that calls for them
- UI: own router, local Inter, shadcn; answers wait for Save; dates typed DD-MM-YYYY
- Documents stored unencrypted during development (differs from plan 1.7); every role may upload;
  the folder's setup moves into the Windows installer (by hand until then, docs/documents.md)
- Spec 2 order: 4a Tally pull, 4b other-side uploads, 4c GST forms, 4d GST recon, 4e liability
  ledger, 4f TDS, 4g payroll, 4h push, 4i annual forms, 4j web connector, 4k LLM
- Spec 2: the plan's dependencies are approved (River, pg_trgm, excelize, go-pdfium, gosseract,
  OpenJDK+FVU, LLM client); formats come from Tally's published help and real Tally replies
- 4a: one Tally company per app company, picked on the first sync and checked by GUID each time;
  scheduled sync off unless CA_TALLY_SYNC_EVERY is set; test company set up by XML import
- 4a: River (not a plain timer), so one job runs even with several servers; its tables come from
  River's own migrator after goose; a year never fully synced is skipped by the schedule
- 4a, learnt from TallyPrime 7.2: `&#4;` in replies is removed; SVFROMDATE/SVTODATE are ignored,
  so dates are filtered by formula; in Educational Mode $$Date reads only the 1st, 2nd and 31st,
  so every limit is the 1st of a month; deletions raise the voucher alteration number too
- 4a: a full sync rewrites every voucher (ledger renames do not alter vouchers); the trial
  balance closes revenue ledgers into Profit & Loss A/c each year; stock is not in it
- 4a: GSTR-1's rate for unregistered sales is the sales ledger's (else its stock items'); a tax
  ledger's own rate (0 in TallyPrime 7.2) is only a fallback; a 0 rate is a note, not a group
- 4a [ASSUMPTION]: every role may link, sync and choose a ledger category; no partitioning yet

## Open questions

- For you or a CA: due dates the plan does not give (PMT-06, GSTR-6, ITC-04, LUT, DIR-3 KYC, ADT-1,
  MGT-7A/8, AOC-4 variants, CSR-2, CRA-2/4, Forms 131, 145/146, 165, 67, 66, PT, LWF, labour
  returns, POSH), the QRMP GSTR-3B 22nd/24th states, when new income-tax numbers start
- For you or a CA: plan 1.4 covers only company income-tax and company-law forms; LLPs,
  partnerships and proprietorships need others, not in the plan [NEEDS CLARIFICATION]
- For you or a CA: the choices for "tax regime" (now: normal, concessional, not sure)
- For you: companies-list counts and a field path per "Still needed" item (not built)
- For you: is one Tally company per GSTIN right? Should linking and categories be CA-only?
- For a CA: the ledger category rules, the year-end close rule, and which rate GSTR-1 uses
