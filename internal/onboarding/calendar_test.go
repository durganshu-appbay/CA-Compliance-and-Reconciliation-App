package onboarding_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/onboarding"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/database/dbtest"
)

var sep15 = time.Date(2026, 9, 15, 0, 0, 0, 0, time.UTC)

// onboardedOnSep15 onboards a profile as of 15 September 2026 (plan 1.8's September case), with
// its last AGM on 30 August 2026 when it is a company.
func onboardedOnSep15(t *testing.T, f fixture, p profile) int64 {
	t.Helper()
	ctx := context.Background()
	id := onboardProfile(t, f, p)
	if _, err := f.pool.Exec(ctx, `UPDATE companies SET onboarded_on = '2026-09-15' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(p.answers["entity_type"], "limited") {
		if _, err := f.s.Save(ctx, f.u, id, map[string]json.RawMessage{"last_agm_date": json.RawMessage(`"2026-08-30"`)}); err != nil {
			t.Fatal(err)
		}
	}
	return id
}

func entry(v onboarding.CalendarView, form, scope, period string) *onboarding.CalendarEntry {
	for i, e := range v.Entries {
		if e.FormCode == form && e.Scope == scope && e.Period == period {
			return &v.Entries[i]
		}
	}
	return nil
}

func undecided(v onboarding.CalendarView, form string) []string {
	for _, u := range v.Undecided {
		if u.FormCode == form {
			return u.WaitingFor
		}
	}
	return nil
}

// Plan 1.8: a company onboarded in September shows every form due from April to August as backlog.
func TestSeptemberOnboardingShowsAprilToAugustAsBacklog(t *testing.T) {
	f := newFixture(t)
	for _, p := range profiles {
		id := onboardedOnSep15(t, f, p)
		v, err := f.s.Calendar(context.Background(), f.u, id, sep15)
		if err != nil {
			t.Fatal(err)
		}
		if v.FinancialYear != "FY 2026-27" || len(v.Entries) == 0 {
			t.Fatalf("%s: %s with %d entries", p.name, v.FinancialYear, len(v.Entries))
		}
		backlog := 0
		for _, e := range v.Entries {
			dueBeforeSep := e.DueDate < "2026-09-01"
			if dueBeforeSep != (e.Status == onboarding.StatusBacklog) {
				t.Errorf("%s: %s %s %s due %s is %s", p.name, e.FormCode, e.Scope, e.Period, e.DueDate, e.Status)
			}
			if e.DueDate < "2026-04-01" || e.DueDate > "2027-03-31" {
				t.Errorf("%s: %s due %s is outside FY 2026-27", p.name, e.FormCode, e.DueDate)
			}
			if dueBeforeSep {
				backlog++
			}
		}
		if backlog == 0 {
			t.Errorf("%s: no backlog", p.name)
		}
	}
}

func TestCalendarOfTheSmallITCompany(t *testing.T) {
	f := newFixture(t)
	id := onboardedOnSep15(t, f, profiles[0])
	v, err := f.s.Calendar(context.Background(), f.u, id, sep15)
	if err != nil {
		t.Fatal(err)
	}
	const gstin = "27AAACW1001A1Z1"
	cases := []struct{ form, scope, period, due, status string }{
		{"GSTR1", gstin, "Mar 2026", "2026-04-11", onboarding.StatusBacklog},
		{"GSTR1", gstin, "Jul 2026", "2026-08-11", onboarding.StatusBacklog},
		{"GSTR1", gstin, "Aug 2026", "2026-09-11", onboarding.StatusOverdue},
		{"GSTR1", gstin, "Feb 2027", "2027-03-11", onboarding.StatusUpcoming},
		{"GSTR3B", gstin, "Aug 2026", "2026-09-20", onboarding.StatusUpcoming},
		{"TDS_CHALLAN", "", "Mar 2026", "2026-04-30", onboarding.StatusBacklog},
		{"TDS_RESIDENT", "", "Q1 2026-27", "2026-07-31", onboarding.StatusBacklog},
		{"TDS_SALARY", "", "Q4 2025-26", "2026-05-31", onboarding.StatusBacklog},
		{"TDS_SALARY_CERT", "", "FY 2025-26", "2026-06-15", onboarding.StatusBacklog},
		{"ADVANCE_TAX", "", "Q2 2026-27", "2026-09-15", onboarding.StatusUpcoming}, // due today
		{"ITR6", "", "FY 2025-26", "2026-10-31", onboarding.StatusUpcoming},
		{"AOC4", "", "FY 2025-26", "2026-09-29", onboarding.StatusUpcoming}, // AGM 30 Aug + 30 days
		{"DPT3", "", "FY 2025-26", "2026-06-30", onboarding.StatusBacklog},
		{"MGT7A", "", "FY 2025-26", "2026-10-29", onboarding.StatusUpcoming}, // AGM 30 Aug + 60 days (s.92(4))
	}
	for _, c := range cases {
		e := entry(v, c.form, c.scope, c.period)
		if e == nil {
			t.Errorf("%s %s: missing", c.form, c.period)
			continue
		}
		if e.DueDate != c.due || e.Status != c.status || !e.NeedsCACheck {
			t.Errorf("%s %s: due %s %s (CA check %v), want %s %s", c.form, c.period, e.DueDate, e.Status, e.NeedsCACheck, c.due, c.status)
		}
	}
	// GSTR-1 for March 2026 is the 5th GSTR-1 backlog item: Mar to Jul.
	n := 0
	for _, e := range v.Entries {
		if e.FormCode == "GSTR1" && e.Status == onboarding.StatusBacklog {
			n++
		}
	}
	if n != 5 {
		t.Errorf("GSTR-1 backlog: %d, want 5 (March to July 2026)", n)
	}
	for _, form := range []string{"DIR3KYC", "PT"} {
		if w := undecided(v, form); len(w) == 0 || !strings.HasPrefix(w[0], "Due date not yet entered") {
			t.Errorf("%s: %q, want due date not yet entered", form, w)
		}
	}
}

func TestQRMPGSTINFilesQuarterly(t *testing.T) {
	f := newFixture(t)
	id := onboardedOnSep15(t, f, profiles[1])
	v, err := f.s.Calendar(context.Background(), f.u, id, sep15)
	if err != nil {
		t.Fatal(err)
	}
	if e := entry(v, "GSTR1", "29AAACL2002B1Z2", "Q1 2026-27"); e == nil || e.DueDate != "2026-07-13" {
		t.Errorf("QRMP GSTR-1 Q1: %+v, want due 13 July", e)
	}
	if e := entry(v, "GSTR1", "29AAACL2002B1Z2", "Apr 2026"); e != nil {
		t.Error("a QRMP GSTIN has no monthly GSTR-1")
	}
	// GSTR-3B: Karnataka (29) files by the 22nd (CGST rule 61(1)(ii)); PMT-06 by the 25th, for the
	// first two months of each quarter (rule 61(3)).
	for _, c := range []struct{ form, period, due string }{
		{"GSTR3B", "Q1 2026-27", "2026-07-22"}, {"PMT06", "Apr 2026", "2026-05-25"}, {"PMT06", "May 2026", "2026-06-25"},
	} {
		if e := entry(v, c.form, "29AAACL2002B1Z2", c.period); e == nil || e.DueDate != c.due || !e.NeedsCACheck {
			t.Errorf("%s %s for a QRMP GSTIN: %+v, want due %s, needs CA check", c.form, c.period, e, c.due)
		}
	}
	if e := entry(v, "PMT06", "29AAACL2002B1Z2", "Jun 2026"); e != nil {
		t.Error("PMT-06 is not paid for the last month of a quarter")
	}
}

func TestFilingsAndExtensions(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	id := onboardedOnSep15(t, f, profiles[0])
	const gstin = "27AAACW1001A1Z1"

	err := f.s.RecordFiling(ctx, f.u, id, onboarding.Filing{FormCode: "GSTR1", Scope: gstin, PeriodStart: "2026-04-01",
		AckNo: "AA2705261234567", FiledOn: "2026-05-10"}, sep15)
	if err != nil {
		t.Fatal(err)
	}
	v, _ := f.s.Calendar(ctx, f.u, id, sep15)
	if e := entry(v, "GSTR1", gstin, "Apr 2026"); e == nil || e.Status != onboarding.StatusFiled || e.AckNo != "AA2705261234567" {
		t.Errorf("filed GSTR-1 April: %+v", e)
	}

	bad := map[string]onboarding.Filing{
		"filedOn":     {FormCode: "GSTR1", Scope: gstin, PeriodStart: "2026-05-01", AckNo: "X", FiledOn: "2026-12-01"},
		"scope":       {FormCode: "GSTR1", Scope: "29AAACW1001A1Z1", PeriodStart: "2026-05-01", AckNo: "X", FiledOn: "2026-06-01"},
		"formCode":    {FormCode: "GSTR99", PeriodStart: "2026-05-01", AckNo: "X", FiledOn: "2026-06-01"},
		"periodStart": {FormCode: "GSTR1", Scope: gstin, PeriodStart: "2026-04-01", AckNo: "Y", FiledOn: "2026-06-01"}, // again
		"ackNo":       {FormCode: "GSTR1", Scope: gstin, PeriodStart: "2026-06-01", AckNo: " ", FiledOn: "2026-07-01"},
	}
	for field, fl := range bad {
		var verr onboarding.ValidationError
		if err := f.s.RecordFiling(ctx, f.u, id, fl, sep15); !errors.As(err, &verr) || verr[field] == "" {
			t.Errorf("%s: err = %v, want a ValidationError for it", field, err)
		}
	}
}

func TestAnExtensionMovesTheDueDate(t *testing.T) {
	ctx := context.Background()
	f := newFixtureOn(t, dbtest.NewOwner(t)) // only the owner may add an extension
	id := onboardedOnSep15(t, f, profiles[0])
	if _, err := f.pool.Exec(ctx, `INSERT INTO due_date_extensions (form_code, period_start, new_due_date, notification)
		VALUES ('GSTR1', '2026-07-01', '2026-09-30', 'test notification')`); err != nil {
		t.Fatal(err)
	}
	v, err := f.s.Calendar(ctx, f.u, id, sep15)
	if err != nil {
		t.Fatal(err)
	}
	e := entry(v, "GSTR1", "27AAACW1001A1Z1", "Jul 2026")
	if e == nil || e.DueDate != "2026-09-30" || !e.Extended || e.Status != onboarding.StatusUpcoming {
		t.Errorf("extended GSTR-1 July: %+v", e)
	}
}

func TestUndecidedFormsAppearInTheCalendar(t *testing.T) {
	f := newFixture(t)
	v, err := f.s.Calendar(context.Background(), f.u, f.compID, sep15)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Entries) != 0 || len(undecided(v, "ITR6")) == 0 || !strings.HasPrefix(undecided(v, "ITR6")[0], "Whether it applies: ") {
		t.Errorf("with no answers: %d entries, ITR-6 undecided %q", len(v.Entries), undecided(v, "ITR6"))
	}
}
