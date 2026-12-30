# Progress

## Current step

Step 4 of 6 (Spec 2) is built (PRs #16 to #26). Follow-ups from your answers of 2026-12-30, three PRs:
A compliance values page (this PR), B LLM settings page, C files users upload. Spec 3 waits.

## Done

Code exists and its tests pass (`go test ./...` and `npm run test:e2e`, locally and in CI).

- 2026-12-22/23 Step 1 (#2); GSTR-1 slice (#3); Spec 1 (#4 to #15): forms, rules, due dates, documents
- 2026-12-28/30 Spec 2: 4a Tally pull, 4b portal, 4c GST forms, 4d recon, 4e liability, 4f TDS,
  4g payroll, 4h push to Tally, 4i ITR-6, 4j web connector, 4k LLM client (#16 to #26)
- 2026-12-30 A compliance values: Settings page; dated versions per firm; CA/manager propose, CA
  confirms; value in force on the date (mid-month splits); recalc marks; values looked up officially

## In progress

- Every rule, threshold, due date, document condition and ledger rule is "needs CA check"
- Spec 1 testing with the CA checklist on the real server; specimen files are outside the repo

## Next steps

1. **Exact next step:** PR B (LLM settings page), then PR C (uploaded files); a CA works through
   "Needs CA check" and "Not entered" on the Compliance values page
2. Test checklist section 10 (Portal data) on the real server; check the GSTR-3B reader on a real PDF
3. Enter one opening bill in the test company; finish Spec 1 checklist section 7; document encryption

## Decisions

- Workflow is this repo's CLAUDE.md and `docs/plan.md`; code repo is `durganshu-appbay/...`
- Multi-firm with `firm_id`; no sign-up; two database logins (owner migrates, `ca_server` runs)
- Money is integer paise in JSON; TypeScript formats it by splitting digits
- golangci-lint and oxlint; CI builds on Windows and Linux; LF line endings
- Spec 1: missing values are "cannot decide"; rule logic changes only by migration, values on the
  Compliance values page (2026-12-30); all roles onboard,
  only the CA approves; the server decides which questions show; a rule applies when true
- 3c-3e: CIN/LLPIN by entity; calendar = current FY; backlog = due before the onboarding month
- UI: own router, local Inter, shadcn; answers wait for Save; dates typed DD-MM-YYYY
- Documents stored unencrypted during development (differs from plan 1.7); every role may upload;
  the folder's setup moves into the Windows installer (by hand until then, docs/documents.md)
- Spec 2 in the order 4a to 4k above (4j web connector, 4k LLM); the plan's dependencies approved
- Spec 2 answers (2026-12-29): PR per sub-step merged on green; my tax values stored as data, marked
  needs CA check; Tally writes only to the test company; FVU and Java allowed; payroll from a
  salary-register template; a minimal CA-only push screen; LLM client tested on a fake; ITR JSON
- 4a: one Tally company per app company; full sync rewrites vouchers; [ASSUMPTION] any role syncs
- 4a, TallyPrime 7.2: `&#4;` removed; SV dates ignored, so formula filters on the 1st of a month
  (Educational Mode); deletions raise the alteration number; GSTR-1 rate from the sales ledger
- 4b: public layouts, invented test files, AIS left out; [ASSUMPTION] GSTR-3B PDF by notified form
- 4c [ASSUMPTION]: form mappings in internal/forms; 4(A), 4(D)(2) from GSTR-2B; blanks by hand
- 4d [ASSUMPTION]: purchase number = Tally reference; probable match = same amounts, numbers 50% alike
- 4e [ASSUMPTION]: set-off by rule 88A; paid = payment vouchers
- 4f: Form 140 from Protean's format v1.1; FVU 1.2 by command line (Java, CA_FVU_DIR; .csi needed)
- 4f [ASSUMPTION]: section codes per TDS ledger chosen by a person; rates from memory (data)
- 4h: entries on existing Tally ledgers only (no new masters); tag CA-PUSH-<id> in the narration;
  confirmed by Tally's master ID after a re-pull; Sales 4 of the test company is now Sales 8 in Tally
- 4i [ASSUMPTION]: ITR-6 schema of AY 2026-27 (V1.0) for later years; revenue, purchases, PBT and
  total assets from Tally's reserved groups; closing stock not in the books read; other ITRs stored
- 4j [ASSUMPTION]: one server process (waiting Tally requests in memory); a request no connector
  takes in 30 s fails and is dropped, so a late connector never sends a stale push
- 4k: the model only suggests ledger categories, kept if a known code; never on a real model yet
- 4g [ASSUMPTION]: ECR 2.0 text layout and ESIC columns from public guides, not yet checked
- A: shipped values in migration 00021 (old value tables no longer read); a later start wins, then
  the firm's own; EPF ceiling by days in the month (EPFO FAQ); TDS interest by each month's 1st;
  Form 140 only for credits from 01-04-2026 [ASSUMPTION: voucher date]; Form 67 is now Form 44

## Open questions

- For a CA: due dates still "Not entered" (ITC-04, LUT, DIR-3 KYC, CSR-2, CRA-2/4, Form 145/146,
  PT, LWF, labour, POSH; notes say what was found); late-deduction TDS interest is not worked out
- For you: ESI limit Rs 25,000 for disabled employees needs a salary-register column (not built)
- For you or a CA: plan 1.4 covers only company income-tax and company-law forms; LLPs,
  partnerships and proprietorships need others, not in the plan [NEEDS CLARIFICATION]
- For you or a CA: the choices for "tax regime" (now: normal, concessional, not sure)
- For you: companies-list counts and a field path per "Still needed" item (not built)
- For you: is one Tally company per GSTIN right? Should linking and categories be CA-only?
- For a CA: the ledger category rules, the year-end close rule, and which rate GSTR-1 uses
- For you: one real filed GSTR-3B PDF to check the reader's layout (structure only)
- For you: a .csi challan file of a TAN you may use, to see FVU make a full upload file
