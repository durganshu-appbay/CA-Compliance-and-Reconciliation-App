package onboarding

import (
	"context"
	"testing"
	"time"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/database/dbtest"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/dbgen"
)

// Amounts in paise.
const (
	lakh  = int64(100_000 * 100)
	crore = int64(10_000_000 * 100)
)

type facts map[string]any

// ruleCases has a passing and a failing case for every rule in migration 00006 (CLAUDE.md:
// every tax rule needs a passing and a failing test). Boundaries come from docs/plan.md 1.4.
var ruleCases = map[string]struct{ pass, fail facts }{
	"R01": {facts{"entity_type": "private_limited"}, facts{"entity_type": "llp"}},
	"R02": {facts{"entity_type": "opc", "small_company": false}, facts{"entity_type": "opc", "small_company": true}},
	"R03": {facts{"entity_type": "private_limited", "small_company": true}, facts{"entity_type": "private_limited", "small_company": false}},
	"R04": {facts{"pays_advance_tax": true}, facts{"pays_advance_tax": false}},
	"R05": { // paid-up ≥ ₹10 crore or turnover ≥ ₹50 crore
		facts{"entity_type": "private_limited", "paid_up_capital": 10 * crore, "turnover_last_year": crore},
		facts{"entity_type": "private_limited", "paid_up_capital": 10*crore - 1, "turnover_last_year": 50*crore - 1}},
	"R06": { // paid-up ≥ ₹5 crore or turnover ≥ ₹100 crore
		facts{"entity_type": "public_limited", "paid_up_capital": crore, "turnover_last_year": 100 * crore},
		facts{"entity_type": "public_limited", "paid_up_capital": 5*crore - 1, "turnover_last_year": 100*crore - 1}},
	"R07": {facts{"has_subsidiaries": true}, facts{"has_subsidiaries": false}},
	"R08": {facts{"meets_csr_thresholds": true}, facts{"meets_csr_thresholds": false}},
	"R09": {facts{"cost_audit_sector": true}, facts{"cost_audit_sector": false}},
	"R10": {facts{"mse_dues_over_45_days": true}, facts{"mse_dues_over_45_days": false}},
	"R11": {facts{"foreign_investment": true}, facts{"foreign_investment": false}},
	"R12": {facts{"gst_registered": true}, facts{"gst_registered": false}},
	"R13": {facts{"gst_registered": true, factQRMP: true}, facts{"gst_registered": true, factQRMP: false}},
	"R14": { // GST turnover above ₹2 crore: exactly ₹2 crore is not above
		facts{"gst_registered": true, "turnover_last_year": 2*crore + 1},
		facts{"gst_registered": true, "turnover_last_year": 2 * crore}},
	"R15": {facts{"gst_turnover_above_5cr": true}, facts{"gst_turnover_above_5cr": false}},
	"R16": {facts{"exports": true, "gst_registered": true}, facts{"exports": true, "gst_registered": false}},
	"R17": {facts{"common_costs_across_gstins": true}, facts{"common_costs_across_gstins": false}},
	"R18": {facts{"job_work": true}, facts{"job_work": false}},
	"R19": {facts{"payment_types": []string{"interest"}}, facts{"payment_types": []string{}}},
	"R20": {facts{"payment_types": []string{"salary"}}, facts{"payment_types": []string{"rent"}}},
	"R21": {facts{"payment_types": []string{"commission"}}, facts{"payment_types": []string{"salary", "non_residents"}}},
	"R22": {facts{"payment_types": []string{"non_residents"}}, facts{"payment_types": []string{"salary"}}},
	"R23": {facts{"collects_tcs": true}, facts{"collects_tcs": false}},
	"R24": {facts{"above_tax_audit_limit": true}, facts{"above_tax_audit_limit": false}},
	"R25": {facts{"foreign_group_transactions": true}, facts{"foreign_group_transactions": false}},
	"R26": {facts{"pays_mat": true}, facts{"pays_mat": false}},
	"R27": {facts{"sft_transactions": true}, facts{"sft_transactions": false}},
	"R28": {facts{"foreign_tax_paid": true}, facts{"foreign_tax_paid": false}},
	"R29": {facts{"employees_total": int64(20)}, facts{"employees_total": int64(19)}},
	"R30": { // 10+ employees and any earning ≤ ₹21,000
		facts{"employees_total": int64(10), "employees_low_wage": int64(1)},
		facts{"employees_total": int64(10), "employees_low_wage": int64(0)}},
	"R31": {facts{"pt_lwf_states": []string{"27"}}, facts{"pt_lwf_states": []string{}}},
	"R32": {facts{"employees_total": int64(1)}, facts{"employees_total": int64(0)}},
	"R33": {facts{"employees_total": int64(10)}, facts{"employees_total": int64(9)}},
	"R34": {facts{"contract_labour": true}, facts{"contract_labour": false}},
}

// loadAll reads the stored question set, thresholds and rules in force on asOf.
func loadAll(t *testing.T, q *dbgen.Queries, asOf time.Time) (*questionSet, map[string]threshold, []rule) {
	t.Helper()
	ctx := context.Background()
	row, err := q.LatestQuestionSet(ctx)
	if err != nil {
		t.Fatal(err)
	}
	qs, err := parseSet(int(row.Version), row.Definition)
	if err != nil {
		t.Fatal(err)
	}
	ths, err := loadThresholds(ctx, q, asOf)
	if err != nil {
		t.Fatal(err)
	}
	rules, err := loadRules(ctx, q, qs, ths, asOf)
	if err != nil {
		t.Fatal(err)
	}
	return qs, ths, rules
}

// allVisible marks every question as showing, so a rule is judged on the facts given alone.
func allVisible(qs *questionSet) map[string]bool {
	v := map[string]bool{}
	for k := range qs.byKey {
		v[k] = true
	}
	return v
}

func TestEveryRuleHasAPassingAndAFailingCase(t *testing.T) {
	q := dbgen.New(dbtest.New(t))
	qs, ths, rules := loadAll(t, q, time.Date(2026, 9, 15, 0, 0, 0, 0, time.UTC))
	if len(rules) != len(ruleCases) {
		t.Errorf("%d rules in force, %d have test cases", len(rules), len(ruleCases))
	}
	for _, r := range rules {
		c, ok := ruleCases[r.id]
		if !ok {
			t.Errorf("rule %s (%s) has no test case", r.id, r.description)
			continue
		}
		vis := allVisible(qs)
		if got, waiting, err := decide(r, qs, c.pass, vis, ths); err != nil || got != Applies {
			t.Errorf("%s %q, passing case %v: got %q (waiting %q, err %v), want applies", r.id, r.description, c.pass, got, waiting, err)
		}
		if got, waiting, err := decide(r, qs, c.fail, vis, ths); err != nil || got != "" {
			t.Errorf("%s %q, failing case %v: got %q (waiting %q, err %v), want does not apply", r.id, r.description, c.fail, got, waiting, err)
		}
	}
}

func TestUnansweredMeansCannotDecide(t *testing.T) {
	q := dbgen.New(dbtest.New(t))
	qs, ths, rules := loadAll(t, q, time.Date(2026, 9, 15, 0, 0, 0, 0, time.UTC))
	for _, r := range rules {
		got, waiting, err := decide(r, qs, facts{}, allVisible(qs), ths)
		if err != nil || got != CannotDecide || len(waiting) == 0 {
			t.Errorf("%s with no answers: got %q, waiting %q, err %v; want cannot decide", r.id, got, waiting, err)
		}
	}
}

func TestHiddenQuestionsAwaitTheirGatingQuestion(t *testing.T) {
	q := dbgen.New(dbtest.New(t))
	qs, ths, rules := loadAll(t, q, time.Date(2026, 9, 15, 0, 0, 0, 0, time.UTC))
	var r18 rule
	for _, r := range rules {
		if r.id == "R18" {
			r18 = r
		}
	}
	// job_work shows only for goods: unanswered "supplies" means R18 waits for that answer.
	vis, _ := qs.visibleKeys(map[string]any{})
	got, waiting, _ := decide(r18, qs, facts{}, vis, ths)
	if got != CannotDecide || len(waiting) != 1 || waiting[0] != "Answer: Does it supply goods, services or both?" {
		t.Errorf("R18 before supplies is answered: %q %q", got, waiting)
	}
	// Services only: job_work does not apply, so neither does R18.
	answered := map[string]any{"supplies": "services"}
	vis, _ = qs.visibleKeys(answered)
	if got, waiting, _ := decide(r18, qs, answered, vis, ths); got != "" {
		t.Errorf("R18 for a services company: %q %q, want does not apply", got, waiting)
	}
}

func TestAThresholdWithoutAValueCannotDecide(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.NewOwner(t) // only the owner may change thresholds
	if _, err := pool.Exec(ctx, `UPDATE thresholds SET value = NULL WHERE key = 'epf_employees_min'`); err != nil {
		t.Fatal(err)
	}
	qs, ths, rules := loadAll(t, dbgen.New(pool), time.Date(2026, 9, 15, 0, 0, 0, 0, time.UTC))
	for _, r := range rules {
		if r.id != "R29" {
			continue
		}
		got, waiting, _ := decide(r, qs, facts{"employees_total": int64(500)}, allVisible(qs), ths)
		if got != CannotDecide || len(waiting) != 1 || waiting[0] != "Value not yet entered: EPF: employees, at least" {
			t.Errorf("R29 without its threshold: %q %q", got, waiting)
		}
	}
}

func TestThresholdsFollowEffectiveDates(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.NewOwner(t)
	// A later value of the EPF threshold, in force from 1 April 2027.
	if _, err := pool.Exec(ctx, `INSERT INTO thresholds (key, description, unit, value, effective_from, source)
		VALUES ('epf_employees_min', 'EPF: employees, at least', 'count', 30, '2027-04-01', 'test')`); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		asOf string
		want int64
	}{{"2027-03-31", 20}, {"2027-04-01", 30}} {
		asOf, _ := time.Parse(time.DateOnly, c.asOf)
		ths, err := loadThresholds(ctx, dbgen.New(pool), asOf)
		if err != nil {
			t.Fatal(err)
		}
		if v := ths["t_epf_employees_min"].value; v == nil || *v != c.want {
			t.Errorf("on %s: EPF threshold %v, want %d", c.asOf, v, c.want)
		}
	}
}
