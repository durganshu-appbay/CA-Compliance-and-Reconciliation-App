# CA Compliance and Reconciliation App

An app for Chartered Accountant (CA) firms in India. It decides which compliance forms a company must file, prepares them from Tally data, reconciles the books against what was filed, and gives the CA one place to review and approve the results.

> **Status:** step 1, the shared foundation, is being built: Go server, PostgreSQL schema, login and roles, audit log and the React shell. The full plan is in [`docs/plan.md`](docs/plan.md); development commands are in [`CLAUDE.md`](CLAUDE.md).

## How it works

1. **Onboard a company.** Its details and answers decide which forms apply and when each is due, including any backlog.
2. **Pull the books from Tally.** Companies without Tally upload documents instead.
3. **Prepare forms.** GST, TDS/TCS, EPF and ESIC forms are filled from Tally data. Annual forms are prepared in the CA's tax software, uploaded and checked.
4. **Reconcile.** Books and prepared forms are compared with filed returns, GSTR-2B and Form 168. Each difference shows its source and the later forms it affects.
5. **Review.** The CA approves, edits or rejects each item. Approved adjustments can be pushed back to Tally.

## Parts

| Spec | Area |
| --- | --- |
| 1 | Company onboarding and form decision |
| 2 | Tally integration, form preparation and reconciliation |
| 3 | CA review dashboard and risk flags |
| 4 | Reporting dashboards |

The build order is in [`CLAUDE.md`](CLAUDE.md). It replaces the owners and timeline in the plan.

## Two ways to run it

| Mode | Setup | Client data |
| --- | --- | --- |
| Offline Windows app | Go server and PostgreSQL on the CA's PC, opened by other staff over the office network | Stays in the office, apart from masked text snippets sent to the cloud LLM |
| Web app | Go server and PostgreSQL in the cloud, with a small connector on the Tally PC | Stored on our cloud server in Mumbai |

## Stack

Go, PostgreSQL 17, React with TypeScript, and Tauri 2 for the Windows app. The LLM is Gemma 4 served by vLLM. See the plan for the full list.

## Use of AI

The LLM only matches unknown labels, proposes form field mappings and reads text from PDFs. It never calculates amounts, compares values or decides findings; code does that.

## Disclaimer

Form rules, thresholds and due dates change often. Every rule must be checked against the official notification before use. The app prepares forms for a CA to review; it does not replace professional judgement.

## License

To be decided.
