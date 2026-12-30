package recon_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/documents"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/forms/prepare"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/portal"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/recon"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tally"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tally/tallytest"
)

// uploadDoc uploads an invented portal file on the Documents tab.
func (e env) uploadDoc(t *testing.T, code, period, name, path string) documents.File {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	f, err := e.docs.Upload(context.Background(), e.user, e.co.ID, code, period, name, data)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func kinds(fs []recon.StoredFinding) map[string]int {
	out := map[string]int{}
	for _, f := range fs {
		out[f.Kind]++
	}
	return out
}

func TestPurchasesAgainstGSTR2B(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	e.syncBooks(t)

	// Clean data: the books and GSTR-2B agree, so there is nothing to report.
	clean := e.uploadDoc(t, "GSTR2B", "2026-04", "2b.json", "testdata/gstr2b-books-202604.json")
	res, err := e.recon.Run(ctx, e.user, e.co.ID, "gstr2b", gstin, "2026-04")
	if err != nil {
		t.Fatal(err)
	}
	if res.Differences != 0 || res.Notes != 0 {
		latest, _ := e.recon.Latest(ctx, e.user, e.co.ID, "gstr2b", gstin, "2026-04")
		t.Fatalf("clean data: %+v %+v", res, latest.Findings)
	}

	// Planted differences, each found once.
	data, err := os.ReadFile("testdata/gstr2b-planted-202604.json")
	if err != nil {
		t.Fatal(err)
	}
	planted, err := e.docs.Replace(ctx, e.user, e.co.ID, clean.ID, "2b-planted.json", data)
	if err != nil {
		t.Fatal(err)
	}
	if res, err = e.recon.Run(ctx, e.user, e.co.ID, "gstr2b", gstin, "2026-04"); err != nil {
		t.Fatal(err)
	}
	run, err := e.recon.Latest(ctx, e.user, e.co.ID, "gstr2b", gstin, "2026-04")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int{recon.KindITCDiffers: 1, recon.KindITCNotIn2B: 1, recon.KindITCProbable: 1,
		recon.KindITCNotInBooks: 1, recon.KindITCTotalDiffers: 3}
	got := kinds(run.Findings)
	for k, n := range want {
		if got[k] != n {
			t.Errorf("%s: %d findings, want %d (all: %v)", k, got[k], n, got)
		}
	}
	if res.Differences != 7 || res.New != 7 {
		t.Errorf("result = %+v", res)
	}
	for _, f := range run.Findings {
		if f.Kind == recon.KindITCDiffers && (f.Field != "cgst" || *f.BooksPaise != 72000 || *f.FiledPaise != 70000) {
			t.Errorf("differs = %+v", f)
		}
		if len(f.Affects) == 0 || f.State != "new" {
			t.Errorf("finding %s: state %q, affects %v", f.Kind, f.State, f.Affects)
		}
	}

	// Run again: the same findings are still open.
	if res, err = e.recon.Run(ctx, e.user, e.co.ID, "gstr2b", gstin, "2026-04"); err != nil || res.Open != 7 || res.New != 0 {
		t.Errorf("second run = %+v, %v", res, err)
	}
	// Fixed (the clean file again): every finding closes.
	cleanData, _ := os.ReadFile("testdata/gstr2b-books-202604.json")
	fixed, err := e.docs.Replace(ctx, e.user, e.co.ID, planted.ID, "2b.json", cleanData)
	if err != nil {
		t.Fatal(err)
	}
	if res, err = e.recon.Run(ctx, e.user, e.co.ID, "gstr2b", gstin, "2026-04"); err != nil || res.Differences != 0 || res.Closed != 7 {
		t.Errorf("fixed run = %+v, %v", res, err)
	}
	run, _ = e.recon.Latest(ctx, e.user, e.co.ID, "gstr2b", gstin, "2026-04")
	if len(run.Closed) != 7 {
		t.Errorf("closed = %+v", run.Closed)
	}
	// Back again: they reopen.
	if _, err := e.docs.Replace(ctx, e.user, e.co.ID, fixed.ID, "2b-planted.json", data); err != nil {
		t.Fatal(err)
	}
	if res, err = e.recon.Run(ctx, e.user, e.co.ID, "gstr2b", gstin, "2026-04"); err != nil || res.Reopened != 7 {
		t.Errorf("returning run = %+v, %v", res, err)
	}
}

func TestPreparedGSTR3BAgainstFiled(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	e.syncBooks(t)
	e.uploadDoc(t, "GSTR2B", "2026-04", "2b.json", "testdata/gstr2b-books-202604.json")
	if _, err := e.recon.Run(ctx, e.user, e.co.ID, "gstr3b", gstin, "2026-04"); !errors.Is(err, recon.ErrNoPrepared) {
		t.Errorf("before preparing: err = %v", err)
	}
	prep := prepare.NewService(e.pool)
	d, err := prep.Prepare(ctx, e.user, e.co.ID, "GSTR3B", gstin, "2026-04")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range d.Fields {
		if f.Paise == nil && !f.Derived {
			if d, err = prep.SetField(ctx, e.user, e.co.ID, d.ID, f.Key, 0); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := e.recon.Run(ctx, e.user, e.co.ID, "gstr3b", gstin, "2026-04"); !errors.Is(err, recon.ErrNoFiledGSTR3B) {
		t.Errorf("before the filed PDF: err = %v", err)
	}

	// A filed return that agrees with the books: no differences, nothing left uncompared.
	filed := e.uploadDoc(t, "GST_FILED", "2026-04", "3b.pdf", "../portal/gstr3b/testdata/gstr3b-202604-books.pdf")
	if _, err := e.recon.Run(ctx, e.user, e.co.ID, "gstr3b", gstin, "2026-04"); !errors.Is(err, recon.ErrGSTR3BNotChecked) {
		t.Errorf("before the figures are checked: err = %v", err)
	}
	e.checkAsRead(t)
	res, err := e.recon.Run(ctx, e.user, e.co.ID, "gstr3b", gstin, "2026-04")
	if err != nil {
		t.Fatal(err)
	}
	if res.Differences != 0 || res.Notes != 0 {
		run, _ := e.recon.Latest(ctx, e.user, e.co.ID, "gstr3b", gstin, "2026-04")
		t.Fatalf("clean data: %+v %+v", res, run.Findings)
	}

	// The other filed return has different figures: each differing cell is found.
	data, _ := os.ReadFile("../portal/gstr3b/testdata/gstr3b-202604.pdf")
	if _, err := e.docs.Replace(ctx, e.user, e.co.ID, filed.ID, "3b.pdf", data); err != nil {
		t.Fatal(err)
	}
	e.checkAsRead(t)
	if res, err = e.recon.Run(ctx, e.user, e.co.ID, "gstr3b", gstin, "2026-04"); err != nil {
		t.Fatal(err)
	}
	run, _ := e.recon.Latest(ctx, e.user, e.co.ID, "gstr3b", gstin, "2026-04")
	var outward bool
	for _, f := range run.Findings {
		if f.Key == "3.1|a|taxable" && *f.BooksPaise == 5000000 && *f.FiledPaise == 31000000 {
			outward = true
		}
	}
	if !outward || res.Differences < 10 || kinds(run.Findings)[recon.KindReturnNotFiled] != 0 {
		t.Errorf("planted: %+v, 3.1(a) found %v, kinds %v", res, outward, kinds(run.Findings))
	}
}

// The backward check: a form prepared before the books changed differs from the books now.
func TestPreparedFormAgainstTheBooksNow(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	e.syncBooks(t)
	prep := prepare.NewService(e.pool)
	if _, err := prep.Prepare(ctx, e.user, e.co.ID, "GSTR1", gstin, "2026-05"); err != nil {
		t.Fatal(err)
	}
	res, err := e.recon.Run(ctx, e.user, e.co.ID, "prepared_gstr1", gstin, "2026-05")
	if err != nil || res.Differences != 0 {
		t.Fatalf("unchanged books: %+v, %v", res, err)
	}
	// In Tally, Sales 5 went from Rs 30,000 to Rs 32,000 (the recorded "changed" state).
	e.fake.SetState(tallytest.Changed)
	if _, err := e.tally.Sync(ctx, e.user, e.co.ID, "2026-27", tally.Full); err != nil {
		t.Fatal(err)
	}
	if res, err = e.recon.Run(ctx, e.user, e.co.ID, "prepared_gstr1", gstin, "2026-05"); err != nil {
		t.Fatal(err)
	}
	run, _ := e.recon.Latest(ctx, e.user, e.co.ID, "prepared_gstr1", gstin, "2026-05")
	var taxable bool
	for _, f := range run.Findings {
		if f.Key == "b2b|taxable" && *f.FiledPaise != *f.BooksPaise {
			taxable = true
		}
		if f.Kind != recon.KindNote && (len(f.Affects) == 0 || f.Affects[0] != "GSTR1: the prepared form itself") {
			t.Errorf("affects = %v", f.Affects)
		}
	}
	if !taxable {
		t.Errorf("findings = %+v", run.Findings)
	}
}

func TestRunRefusesAnUnknownPair(t *testing.T) {
	e := setup(t)
	if _, err := e.recon.Run(context.Background(), e.user, e.co.ID, "gstr9", gstin, "2026-04"); !errors.Is(err, recon.ErrBadPair) {
		t.Errorf("err = %v", err)
	}
}

// checkAsRead checks the figures of the newest unchecked filed GSTR-3B as they were read.
func (e env) checkAsRead(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	p := portal.NewService(e.pool)
	reads, err := p.List(ctx, e.user, e.co.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range reads {
		if r.Kind != "gstr3b" || r.Check != nil {
			continue
		}
		var sum struct{ Cells []portal.CheckedCell }
		if err := json.Unmarshal(r.Summary, &sum); err != nil {
			t.Fatal(err)
		}
		if _, err := p.CheckGSTR3B(ctx, e.user, e.co.ID, r.ID, portal.CheckInput{Cells: sum.Cells}); err != nil {
			t.Fatal(err)
		}
		return
	}
	t.Fatal("no unchecked filed GSTR-3B")
}
