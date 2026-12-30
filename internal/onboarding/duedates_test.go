package onboarding

import (
	"context"
	"testing"
	"time"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/database/dbtest"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/dbgen"
)

// Due dates of the seeded rules (docs/plan.md 1.5) for chosen periods of FY 2025-26 and 2026-27.
// period is the period's label as the calendar shows it.
var dueCases = []struct {
	rule, period, want string
	agm                string // AGM date for after_agm rules
}{
	{rule: "D01", period: "Apr 2026", want: "2026-05-11"}, // GSTR-1 monthly
	{rule: "D01", period: "Dec 2026", want: "2027-01-11"}, // across the calendar year
	{rule: "D02", period: "Q1 2026-27", want: "2026-07-13"},
	{rule: "D02", period: "Q4 2026-27", want: "2027-04-13"},
	{rule: "D03", period: "Mar 2027", want: "2027-04-20"},
	{rule: "D05", period: "Feb 2027", want: "2027-03-07"}, // TDS challan
	{rule: "D05", period: "Mar 2027", want: "2027-04-30"}, // 30 April for March
	{rule: "D06", period: "Q1 2026-27", want: "2026-07-31"},
	{rule: "D07", period: "Q3 2026-27", want: "2027-01-31"},
	{rule: "D08", period: "Q4 2026-27", want: "2027-05-31"},
	{rule: "D09", period: "Q4 2026-27", want: "2027-04-15"}, // Form 143: 15th after the quarter
	{rule: "D10", period: "Apr 2026", want: "2026-05-15"},
	{rule: "D11", period: "Mar 2027", want: "2027-04-15"},
	{rule: "D12", period: "Q1 2026-27", want: "2026-06-15"}, // advance tax, within the quarter
	{rule: "D12", period: "Q4 2026-27", want: "2027-03-15"},
	{rule: "D13", period: "FY 2025-26", want: "2026-06-15"}, // Form 130, after the year
	{rule: "D14", period: "FY 2025-26", want: "2026-06-30"},
	{rule: "D15", period: "H1 2026-27", want: "2026-10-31"}, // MSME-1
	{rule: "D15", period: "H2 2026-27", want: "2027-04-30"},
	{rule: "D16", period: "FY 2025-26", want: "2026-09-30"},
	{rule: "D17", period: "FY 2025-26", want: "2026-10-31"},
	{rule: "D18", period: "FY 2025-26", want: "2026-10-31"},
	{rule: "D19", period: "FY 2025-26", want: "2026-10-28", agm: "2026-09-28"},
	{rule: "D20", period: "FY 2025-26", want: "2026-11-27", agm: "2026-09-28"},
	{rule: "D21", period: "FY 2025-26", want: "2026-12-31"},
	{rule: "D22", period: "FY 2025-26", want: "2026-12-31"},
	{rule: "D23", period: "FY 2025-26", want: "2026-07-15"},
}

func TestSeededDueDates(t *testing.T) {
	ctx := context.Background()
	rules, err := loadDueRules(ctx, dbgen.New(dbtest.New(t)), 0, time.Date(2026, 9, 15, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]dueRule{}
	for _, r := range rules {
		byID[r.id] = r
	}
	for _, c := range dueCases {
		r, ok := byID[c.rule]
		if !ok || r.params == nil {
			t.Errorf("%s: no rule with a value", c.rule)
			continue
		}
		pers, err := periods(r.kind, *r.params, 2026)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for i, per := range pers {
			if per.label != c.period {
				continue
			}
			found = true
			var agm *time.Time
			if c.agm != "" {
				d, _ := time.Parse(time.DateOnly, c.agm)
				agm = &d
			}
			due, ok, err := dueDate(r.kind, *r.params, per, i%periodsPerYear(r, len(pers)), agm)
			if err != nil || !ok || due.Format(time.DateOnly) != c.want {
				t.Errorf("%s (%s) for %s: got %s (ok %v, err %v), want %s", c.rule, r.description, c.period,
					due.Format(time.DateOnly), ok, err, c.want)
			}
		}
		if !found {
			t.Errorf("%s: no period %q", c.rule, c.period)
		}
	}
}

func TestAfterAGMNeedsTheAGMDate(t *testing.T) {
	p := dueParams{Days: 30}
	if _, ok, _ := dueDate(KindAfterAGM, p, split(2025, 1)[0], 0, nil); ok {
		t.Error("an after-AGM due date without an AGM date should not be known")
	}
}

func TestEveryFormHasADueDateRule(t *testing.T) {
	ctx := context.Background()
	q := dbgen.New(dbtest.New(t))
	rules, err := loadDueRules(ctx, q, 0, time.Date(2026, 9, 15, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	forms, err := q.ListForms(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range forms {
		has := false
		for _, r := range rules {
			has = has || r.form == f.Code
		}
		if !has {
			t.Errorf("form %s has no due-date rule", f.Code)
		}
	}
}
