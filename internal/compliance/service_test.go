package compliance_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/companies"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/compliance"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/forms/prepare"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/onboarding"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/database/dbtest"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/dbgen"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tally"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tally/tallytest"
)

type fixture struct {
	pool                        *pgxpool.Pool
	s                           *compliance.Service
	ca, manager, trainee, admin auth.User
	otherCA                     auth.User
}

func setup(t *testing.T) fixture {
	t.Helper()
	ctx := context.Background()
	pool := dbtest.New(t)
	as := auth.NewService(pool, time.Hour)
	user := func(firm, email string, role auth.Role) auth.User {
		u, err := as.CreateUser(ctx, firm, email, "Test "+string(role), role, "a long test password")
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	return fixture{pool: pool, s: compliance.NewService(pool),
		ca: user("Test Firm", "ca@example.test", auth.RoleCA), manager: user("Test Firm", "m@example.test", auth.RoleManager),
		trainee: user("Test Firm", "t@example.test", auth.RoleTrainee), admin: user("Test Firm", "a@example.test", auth.RoleAdmin),
		otherCA: user("Other Firm", "ca@other.test", auth.RoleCA)}
}

func amount(n int64) *int64 { return &n }

func (f fixture) on(t *testing.T, u auth.User, item, date string) compliance.Version {
	t.Helper()
	set, err := compliance.Load(context.Background(), dbgen.New(f.pool), u.FirmID, item)
	if err != nil {
		t.Fatal(err)
	}
	d, _ := time.Parse(time.DateOnly, date)
	return set.On(item, d)
}

func TestOnlyACAOrManagerProposesAndOnlyACAConfirms(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	p := compliance.Proposal{Item: "rate.gst_interest_late_payment", Amount: amount(2400), From: "2027-04-01", Source: "Test notification 1/2027"}
	for _, u := range []auth.User{f.trainee, f.admin} {
		if _, _, err := f.s.Propose(ctx, u, p); !errors.Is(err, compliance.ErrCannotAdd) {
			t.Errorf("%s proposed: %v", u.Role, err)
		}
	}
	id, _, err := f.s.Propose(ctx, f.manager, p)
	if err != nil {
		t.Fatal(err)
	}
	if v := f.on(t, f.ca, p.Item, "2027-04-01"); v.ID != id || v.Status != compliance.NeedsCACheck || v.AddedBy != "Test manager" {
		t.Errorf("after proposing: %+v, want the new version, needing a CA check", v)
	}
	if v := f.on(t, f.ca, p.Item, "2027-03-31"); *v.Amount != 1800 {
		t.Errorf("the day before: %d, want 1800", *v.Amount)
	}
	for _, u := range []auth.User{f.manager, f.trainee, f.admin} {
		if err := f.s.Confirm(ctx, u, id); !errors.Is(err, compliance.ErrCAOnly) {
			t.Errorf("%s confirmed: %v", u.Role, err)
		}
	}
	if err := f.s.Confirm(ctx, f.ca, id); err != nil {
		t.Fatal(err)
	}
	if v := f.on(t, f.ca, p.Item, "2027-04-01"); v.Status != compliance.Confirmed || v.ConfirmedBy != "Test ca" {
		t.Errorf("after confirming: %+v", v)
	}
	// A CA may confirm a value they proposed themselves.
	own, _, err := f.s.Propose(ctx, f.ca, compliance.Proposal{Item: "qrmp.27", Amount: amount(22), From: "2027-01-01", Source: "test"})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.s.Confirm(ctx, f.ca, own); err != nil {
		t.Errorf("a CA confirming their own value: %v", err)
	}
	var entries int
	if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE entity = 'compliance_value'`).Scan(&entries); err != nil {
		t.Fatal(err)
	}
	if entries != 4 {
		t.Errorf("%d audit entries, want 4 (two proposals, two confirmations)", entries)
	}
}

func TestAFirmsValueIsForThatFirmOnly(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	id, _, err := f.s.Propose(ctx, f.ca, compliance.Proposal{Item: "threshold.gstr1_b2cl_min", Amount: amount(5000000), From: "2027-04-01", Source: "test"})
	if err != nil {
		t.Fatal(err)
	}
	if v := f.on(t, f.otherCA, "threshold.gstr1_b2cl_min", "2027-04-01"); *v.Amount != 10000000 || v.FirmOwn {
		t.Errorf("the other firm sees %+v, want the shipped Rs 1 lakh", v)
	}
	if err := f.s.Confirm(ctx, f.otherCA, id); !errors.Is(err, compliance.ErrNotFound) {
		t.Errorf("another firm's CA confirmed it: %v", err)
	}
	// A confirmation of a shipped value is for the confirming firm only.
	shipped := f.on(t, f.ca, "rate.gst_interest_late_payment", "2026-05-01")
	if err := f.s.Confirm(ctx, f.ca, shipped.ID); err != nil {
		t.Fatal(err)
	}
	if v := f.on(t, f.otherCA, "rate.gst_interest_late_payment", "2026-05-01"); v.Status != compliance.NeedsCACheck {
		t.Errorf("the other firm's status: %s, want needs CA check", v.Status)
	}
}

func TestAProposalNeedsASourceAndAValueOfTheRightKind(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	for _, c := range []struct {
		p     compliance.Proposal
		field string
	}{
		{compliance.Proposal{Item: "rate.eps_rate", Amount: amount(833)}, "source"},
		{compliance.Proposal{Item: "rate.eps_rate", Amount: amount(20000), Source: "x"}, "amount"},
		{compliance.Proposal{Item: "qrmp.27", Amount: amount(32), Source: "x"}, "amount"},
		{compliance.Proposal{Item: "due.D03", Params: json.RawMessage(`{"day": 0}`), Source: "x"}, "params"},
		{compliance.Proposal{Item: "due.D06", Params: json.RawMessage(`{"dates": ["7-31"], "anchor": "start"}`), Source: "x"}, "params"},
		{compliance.Proposal{Item: "form_numbers.income_tax_2025_from", Date: "1-4-2026", Source: "x"}, "date"},
		{compliance.Proposal{Item: "rate.eps_rate", Amount: amount(833), Source: "x", From: "2026-05-01", To: "2026-04-01"}, "to"},
	} {
		_, _, err := f.s.Propose(ctx, f.ca, c.p)
		var v compliance.ValidationError
		if !errors.As(err, &v) || v[c.field] == "" {
			t.Errorf("%+v: %v, want a message for %s", c.p, err, c.field)
		}
	}
	if _, _, err := f.s.Propose(ctx, f.ca, compliance.Proposal{Item: "due.D03", Params: json.RawMessage(`{"day": 22}`), From: "2027-04-01", Source: "x"}); err != nil {
		t.Errorf("a valid due date: %v", err)
	}
	if _, _, err := f.s.Propose(ctx, f.ca, compliance.Proposal{Item: "nope.x", Amount: amount(1), Source: "x"}); !errors.Is(err, compliance.ErrNotFound) {
		t.Errorf("an unknown item: %v", err)
	}
}

// The values shipped by migration 00021, looked up in official sources (needs CA check).
func TestShippedValues(t *testing.T) {
	f := setup(t)
	for _, c := range []struct {
		item, on string
		want     int64 // -1: not entered
	}{
		{"threshold.eps_wage_ceiling", "2026-09-16", 1500000},
		{"threshold.eps_wage_ceiling", "2026-09-17", 2500000},
		{"threshold.esi_wage_limit", "2026-12-01", 2100000},
		{"rate.tds_no_pan_rate", "2026-05-01", 2000},
		{"tds_no_pan.1031", "2026-05-01", 500},
		{"tds_no_pan.1031", "2026-03-31", -1},
		{"rate.tds_interest_late_deduction", "2026-05-01", 100},
		{"qrmp.29", "2026-05-01", 22},
		{"qrmp.09", "2026-05-01", 24},
		{"qrmp.97", "2026-05-01", -1},
		{"tds.1031.any", "2026-05-01", 10},
	} {
		v := f.on(t, f.ca, c.item, c.on)
		switch {
		case c.want == -1 && v.Status != compliance.NotEntered:
			t.Errorf("%s on %s: %+v, want not entered", c.item, c.on, v)
		case c.want != -1 && (v.Amount == nil || *v.Amount != c.want || v.Status != compliance.NeedsCACheck || v.Source == ""):
			t.Errorf("%s on %s: %+v, want %d needing a CA check, with a source", c.item, c.on, v, c.want)
		}
	}
	for item, want := range map[string]string{"due.D25": `{"day": 25, "not_quarter_end": true}`, "due.D04": `{"state_day": true}`,
		"form_numbers.income_tax_2025_from": `{"date": "2026-04-01"}`} {
		if v := f.on(t, f.ca, item, "2026-05-01"); string(v.Params) != want {
			t.Errorf("%s: %s, want %s", item, v.Params, want)
		}
	}
	for _, item := range []string{"due.D29", "due.D36", "due.D43"} {
		if v := f.on(t, f.ca, item, "2026-05-01"); v.Status != compliance.NotEntered || v.Note == "" {
			t.Errorf("%s: %+v, want not entered with what was found in the note", item, v)
		}
	}
}

// Changing a value marks the prepared forms that used the old one, never the filed ones, and
// never changes them.
func TestAChangeMarksPreparedFormsForRecalculation(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	const gstin = "27AAACS1234Q1Z5"
	co, err := companies.NewService(f.pool).Create(ctx, "Test Firm", "Shree Test Traders Pvt Ltd", "AAACS1234Q", gstin)
	if err != nil {
		t.Fatal(err)
	}
	fake := tallytest.New()
	t.Cleanup(fake.Close)
	ts := tally.NewService(f.pool, tally.NewClient(fake.URL))
	if _, err := ts.Link(ctx, f.ca, co.ID, "6f6dba9d-b9fe-482f-b6bc-5e971f515371"); err != nil {
		t.Fatal(err)
	}
	if _, err := ts.Sync(ctx, f.ca, co.ID, "2026-27", tally.Full); err != nil {
		t.Fatal(err)
	}
	ps := prepare.NewService(f.pool)
	april, err := ps.Prepare(ctx, f.ca, co.ID, "GSTR1", gstin, "2026-04")
	if err != nil {
		t.Fatal(err)
	}
	may, err := ps.Prepare(ctx, f.ca, co.ID, "GSTR1", gstin, "2026-05")
	if err != nil {
		t.Fatal(err)
	}
	if err := onboarding.NewService(f.pool).RecordFiling(ctx, f.ca, co.ID, onboarding.Filing{FormCode: "GSTR1", Scope: gstin,
		PeriodStart: "2026-05-01", AckNo: "TEST-ACK-1", FiledOn: "2026-06-10"}, time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	p := compliance.Proposal{Item: "threshold.gstr1_b2cl_min", Amount: amount(5000000), From: "2026-04-01", Source: "test"}
	preview, err := f.s.Preview(ctx, f.ca, p)
	if err != nil {
		t.Fatal(err)
	}
	if len(preview.PreparedForms) != 1 || preview.PreparedForms[0].ID != april.ID {
		t.Fatalf("preview: %+v, want April's GSTR-1 only (May is filed)", preview.PreparedForms)
	}
	other, err := f.s.Preview(ctx, f.otherCA, p)
	if err != nil {
		t.Fatal(err)
	}
	if len(other.PreparedForms) != 0 {
		t.Errorf("another firm's preview lists %+v", other.PreparedForms)
	}
	before, err := ps.Get(ctx, f.ca, co.ID, april.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, imp, err := f.s.Propose(ctx, f.ca, p); err != nil || len(imp.PreparedForms) != 1 {
		t.Fatalf("propose: %+v %v", imp, err)
	}
	got, err := ps.Get(ctx, f.ca, co.ID, april.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Recalc) != 1 || !reflect.DeepEqual(got.Fields, before.Fields) {
		t.Errorf("April after the change: recalc %q; the form must be marked and unchanged", got.Recalc)
	}
	if got, _ := ps.Get(ctx, f.ca, co.ID, may.ID); len(got.Recalc) != 0 {
		t.Errorf("filed May was marked: %q", got.Recalc)
	}
	again, err := ps.Prepare(ctx, f.ca, co.ID, "GSTR1", gstin, "2026-04")
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := ps.Get(ctx, f.ca, co.ID, again.ID); len(got.Recalc) != 0 {
		t.Errorf("prepared again, still marked: %q", got.Recalc)
	}
}
