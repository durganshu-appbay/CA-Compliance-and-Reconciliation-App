package liability_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/companies"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/liability"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/database/dbtest"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/recon"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tally"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tally/tallytest"
)

const gstin = "27AAACS1234Q1Z5"

// Invented firm and company; the books are the recorded invented Tally test company.
type env struct {
	pool *pgxpool.Pool
	u    auth.User
	coID int64
	t    *tally.Service
	fake *tallytest.Fake
	s    *liability.Service
}

func setup(t *testing.T) env {
	t.Helper()
	ctx := context.Background()
	pool := dbtest.New(t)
	u, err := auth.NewService(pool, time.Hour).CreateUser(ctx, "Test Firm", "trainee@example.test", "Test Trainee",
		auth.RoleTrainee, "a long test password")
	if err != nil {
		t.Fatal(err)
	}
	co, err := companies.NewService(pool).Create(ctx, "Test Firm", "Shree Test Traders Pvt Ltd", "AAACS1234Q", gstin)
	if err != nil {
		t.Fatal(err)
	}
	fake := tallytest.New()
	t.Cleanup(fake.Close)
	e := env{pool: pool, u: u, coID: co.ID, t: tally.NewService(pool, tally.NewClient(fake.URL)), fake: fake, s: liability.NewService(pool)}
	if _, err := e.t.Link(ctx, u, co.ID, "6f6dba9d-b9fe-482f-b6bc-5e971f515371"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.t.Sync(ctx, u, co.ID, "2026-27", tally.Full); err != nil {
		t.Fatal(err)
	}
	// The test company's TDS ledger is not under a TDS tax type in Tally, so a person marks it.
	ledgers, _, err := e.t.Ledgers(ctx, u, co.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range ledgers {
		if l.Name == "TDS Payable 194C" {
			if err := e.t.SetCategory(ctx, u, co.ID, l.GUID, "tds"); err != nil {
				t.Fatal(err)
			}
		}
	}
	return e
}

func head(v liability.View, name string) liability.Head {
	for _, h := range v.Heads {
		if h.Head == name {
			return h
		}
	}
	return liability.Head{}
}

func TestLedgerFromTheBooks(t *testing.T) {
	e := setup(t)
	v, err := e.s.Get(context.Background(), e.u, e.coID, "2026-27", time.Date(2026, 6, 30, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	// TDS deducted on 2 April, paid on 2 May (before 7 May): nothing short, no interest.
	tds := head(v, "TDS Payable 194C").Months[0]
	if tds.Due != 100000 || tds.Paid != 100000 || tds.ShortfallAtDue != 0 || tds.Interest != 0 ||
		tds.DueDate.Format("2006-01-02") != "2026-05-07" {
		t.Errorf("TDS April = %+v", tds)
	}
	// GST April after ITC set-off: only SGST 1,510 left in cash, and no GST payment in the books:
	// short on 20 May, interest for 41 days to 30 June at 18% a year.
	sgst := head(v, "sgst").Months[0]
	if sgst.Due != 151000 || sgst.ShortfallAtDue != 151000 || sgst.Interest != 3053 {
		t.Errorf("SGST April = %+v", sgst)
	}
	if cgst := head(v, "cgst").Months[0]; cgst.Due != 0 {
		t.Errorf("CGST April = %+v", cgst)
	}
	// May carries April's SGST: expected = May's SGST plus 1,510.
	may := head(v, "sgst").Months[1]
	if may.Opening != 151000 || may.Expected != may.Due+151000 {
		t.Errorf("SGST May = %+v", may)
	}
}

// Planted: the TDS payment of 2 May was deleted in Tally, so April's TDS is short and carried.
func TestShortfallIsAFinding(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	r := recon.NewService(e.pool)
	if _, err := r.Run(ctx, e.u, e.coID, "liability", gstin, "2026-04"); err != nil {
		t.Fatal(err)
	}
	run, err := r.Latest(ctx, e.u, e.coID, "liability", gstin, "2026-04")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range run.Findings {
		if f.Key == "TDS|TDS Payable 194C|2026-04" {
			t.Errorf("TDS was paid on time, but: %+v", f)
		}
	}

	e.fake.SetState(tallytest.Changed)
	if _, err := e.t.Sync(ctx, e.u, e.coID, "2026-27", tally.Full); err != nil {
		t.Fatal(err)
	}
	res, err := r.Run(ctx, e.u, e.coID, "liability", gstin, "2026-04")
	if err != nil {
		t.Fatal(err)
	}
	run, _ = r.Latest(ctx, e.u, e.coID, "liability", gstin, "2026-04")
	var tds bool
	for _, f := range run.Findings {
		if f.Key == "TDS|TDS Payable 194C|2026-04" && *f.BooksPaise == 100000 && *f.FiledPaise == 0 && f.State == "new" {
			tds = true
		}
	}
	if !tds || res.New != 1 || res.Open != 1 {
		t.Errorf("result %+v, findings %+v", res, run.Findings)
	}
}

func TestLedgerRefuses(t *testing.T) {
	e := setup(t)
	if _, err := e.s.Get(context.Background(), e.u, e.coID, "2025-26", time.Now()); !errors.Is(err, liability.ErrNoBooks) {
		t.Errorf("unsynced year: err = %v", err)
	}
	stranger := e.u
	stranger.FirmID++
	if _, err := e.s.Get(context.Background(), stranger, e.coID, "2026-27", time.Now()); !errors.Is(err, companies.ErrNotFound) {
		t.Errorf("other firm: err = %v", err)
	}
}
