# Progress

## Current step

Step 4 of 6 (Spec 2), built in one go as agreed on 2026-12-29: a PR per sub-step, merged when CI is
green. 4a to 4g are merged; 4h (push) is half done on branch spec2/tally-push. Step 3 (Spec 1) testing goes on.

## Done

Code exists and its tests pass (`go test ./...` and `npm run test:e2e`, locally and in CI).

- 2026-12-22/23 Step 1 foundation (PR #2); step 2 GSTR-1 slice (PR #3); Spec 1 (PRs #4 to #15):
  45 forms, 34 rules, 47 due dates, 38 documents, UI, uploads
- 2026-12-28/29 4a Tally pull (PR #16); 4b portal uploads read on Documents, Portal data tab (PR #17)
- 2026-12-29 4c GST forms (#18); 4d GST recon (#19); 4e liability ledger (#20); 4f TDS: Form 140,
  FVU check, rate check, Form 168 (#21); 4g payroll: salary register, EPF ECR, ESIC (#22)

## In progress

- Every rule, threshold, due date, document condition and ledger rule is "needs CA check"
- Spec 1 testing with the CA checklist on the real server; specimen files are outside the repo
- 4h on spec2/tally-push (not merged): server side and tests done; Push tab UI, e2e and PR left

## Next steps

1. **Exact next step:** 4h Push tab (list, propose form, preview, Approve/Push CA-only), e2e, PR; then 4i-4k
2. Test checklist section 10 (Portal data) on the real server; check the GSTR-3B reader on a real PDF
3. Enter one opening bill in the test company; finish Spec 1 checklist section 7; document encryption

## Decisions

- Workflow is this repo's CLAUDE.md and `docs/plan.md`; code repo is `durganshu-appbay/...`
- Multi-firm with `firm_id`; no sign-up; two database logins (owner migrates, `ca_server` runs)
- Money is integer paise in JSON; TypeScript formats it by splitting digits
- golangci-lint and oxlint; CI builds on Windows and Linux; LF line endings
- Spec 1: missing values are "cannot decide"; rules change only by migration; all roles onboard,
  only the CA approves; the server decides which questions show; a rule applies when true
- 3c-3e: CIN/LLPIN by entity; calendar = current FY; backlog = due before the onboarding month
- UI: own router, local Inter, shadcn; answers wait for Save; dates typed DD-MM-YYYY
- Documents stored unencrypted during development (differs from plan 1.7); every role may upload;
  the folder's setup moves into the Windows installer (by hand until then, docs/documents.md)
- Spec 2: order 4a pull, 4b uploads, 4c GST forms, 4d GST recon, 4e liability ledger, 4f TDS, 4g
  payroll, 4h push, 4i annual forms, 4j web connector, 4k LLM; the plan's dependencies are approved
- Spec 2 answers (2026-12-29): PR per sub-step merged on green; my tax values stored as data, marked
  needs CA check; Tally writes only to the test company; FVU and Java allowed; payroll from a
  salary-register template; a minimal CA-only push screen; LLM client tested on a fake; ITR JSON
- 4a: one Tally company per app company (GUID checked); River schedule off unless set; full sync
  rewrites vouchers; revenue closes into Profit & Loss A/c yearly; [ASSUMPTION] any role may sync
- 4a, TallyPrime 7.2: `&#4;` removed; SV dates ignored, so formula filters on the 1st of a month
  (Educational Mode); deletions raise the alteration number; GSTR-1 rate from the sales ledger
- 4b: public layouts (GSTN sample GSTR-2B, open-source 26AS readers); invented test files; AIS
  left out; [ASSUMPTION] GSTR-3B PDF by the notified form; files read on upload or refused
- 4c [ASSUMPTION]: GSTR-1 and GSTR-3B mappings in internal/forms (B2CL limit is data); 4(A) and
  4(D)(2) from the GSTR-2B summary; what the books cannot give is blank, entered by hand
- 4d [ASSUMPTION]: purchase number = Tally reference; probable match = same supplier and amounts,
  numbers 50% alike; form_dependencies (data) says which forms a finding affects
- 4e [ASSUMPTION]: rates in tax_rates (GST 18% a year, TDS 1.5% a month or part), due dates from
  due_date_rules; set-off by rule 88A; GST due = books' output less ITC; paid = payment vouchers
- 4f: Form 140 layout from Protean's format v1.1 (22-07-2026); FVU 1.2 runs by command line (needs
  Java, a desktop, CA_FVU_DIR); FVU makes the upload file only with the TAN's .csi from the portal
- 4f [ASSUMPTION]: section codes per TDS ledger chosen by a person; rates from memory (data)
- 4h: entries on existing Tally ledgers only (no new masters); tag CA-PUSH-<id> in the narration;
  confirmed by Tally's master ID after a re-pull; Sales 4 of the test company is now Sales 8 in Tally
- 4g [ASSUMPTION]: ECR 2.0 text layout and ESIC columns from public guides, not yet checked
  against EPFO's or ESIC's official file; EPF/EPS/ESI rates and ceilings from memory (data)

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
- For you: one real filed GSTR-3B PDF to check the reader's layout (structure only)
- For you: a .csi challan file of a TAN you may use, to see FVU make a full upload file
