package tally_test

import (
	"context"
	"errors"
	"testing"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tally"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tally/tallytest"
)

func (e env) trialBalance(t *testing.T) map[string]tally.TBRow {
	t.Helper()
	tb, err := e.svc.TrialBalance(context.Background(), e.user, e.co.ID, "2026-27")
	if err != nil {
		t.Fatal(err)
	}
	if len(tb.Months) != 12 || tb.Months[0] != "2026-04" || tb.Months[11] != "2027-03" {
		t.Errorf("months: %v", tb.Months)
	}
	// Debits equal credits at every month's end: the opening balances and every voucher balance.
	for i, m := range tb.Months {
		var sum int64
		for _, r := range tb.Ledgers {
			sum += r.Months[i].Closing
		}
		if sum != 0 {
			t.Errorf("%s: closing balances add up to %d paise, not zero", m, sum)
		}
	}
	by := map[string]tally.TBRow{}
	for _, r := range tb.Ledgers {
		by[r.Ledger] = r
	}
	return by
}

func TestTrialBalanceByMonth(t *testing.T) {
	e := setup(t)
	e.link(t)
	if _, err := e.svc.TrialBalance(context.Background(), e.user, e.co.ID, "2026-27"); !errors.Is(err, tally.ErrYearsMissing) {
		t.Errorf("before any sync: got %v, want ErrYearsMissing", err)
	}
	e.sync(t, tally.Full)
	tb := e.trialBalance(t)

	// Worked by hand from the imported vouchers; Tally's own Trial Balance shows the same at 31 May.
	bank := tb["Test Bank Current A/c"]
	if bank.Opening != -50000000 || bank.Months[0].Closing != -46736000 || bank.Months[1].Closing != -44096000 {
		t.Errorf("bank: opening %d, April %d, May %d; want -50000000, -46736000, -44096000",
			bank.Opening, bank.Months[0].Closing, bank.Months[1].Closing)
	}
	if m := bank.Months[0]; m.Debit != -1180000 || m.Credit != 4444000 {
		t.Errorf("bank in April: debit %d, credit %d; want -1180000, 4444000", m.Debit, m.Credit)
	}
	if s := tb["Sales 18%"]; s.Months[0].Closing != 4500000 || s.Months[1].Closing != 11300000 || s.Months[11].Closing != 11300000 {
		t.Errorf("Sales 18%%: April %d, May %d, March %d", s.Months[0].Closing, s.Months[1].Closing, s.Months[11].Closing)
	}
	if s := tb["Sales 18%"]; s.PrimaryGroup != "Sales Accounts" {
		t.Errorf("Sales 18%% group: %+v", s)
	}
	if d := tb["Delhi Hardware Ltd"]; d.Months[1].Closing != 3422000 {
		t.Errorf("Delhi Hardware Ltd at 31 May: %d, want 3422000", d.Months[1].Closing)
	}

	// After Payment 4 (Rs 1,000 from the bank) was deleted in Tally.
	e.fake.SetState(tallytest.Changed)
	e.sync(t, tally.Changes)
	if bank := e.trialBalance(t)["Test Bank Current A/c"]; bank.Months[1].Closing != -44196000 {
		t.Errorf("bank at 31 May after the deletion: %d, want -44196000", bank.Months[1].Closing)
	}
}

func TestOutstandingBills(t *testing.T) {
	e := setup(t)
	e.link(t)
	e.sync(t, tally.Full)
	bills, err := e.svc.Bills(context.Background(), e.user, e.co.ID, day("2026-06-01"))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int64{}
	for _, b := range bills {
		got[b.Party+" "+b.Name] = b.Amount
	}
	want := map[string]int64{
		"Sample Traders 6":          -4720000, // Sales 6, not yet received
		"Local Buyer One 4":         -1770000,
		"Local Buyer One 5":         -3304000, // Sales 5 less Credit Note 1
		"Walk-in Customer 3":        -525000,
		"Delhi Hardware Ltd DHL/55": 1298000, // less Debit Note 1
		"Delhi Hardware Ltd DHL/56": 2124000,
	}
	if len(got) != len(want) {
		t.Errorf("got %d outstanding bills, want %d: %v", len(got), len(want), got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: %d paise outstanding, want %d", k, got[k], v)
		}
	}
	for _, b := range bills {
		if b.Due != nil {
			t.Errorf("%s %s has a due date; the imported bills have no credit period", b.Party, b.Name)
		}
	}
}

func TestLedgerCategories(t *testing.T) {
	e := setup(t)
	e.link(t)
	e.sync(t, tally.Full)
	ctx := context.Background()
	category := func() map[string]tally.LedgerCategory {
		ls, opts, err := e.svc.Ledgers(ctx, e.user, e.co.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(opts) < 20 {
			t.Errorf("only %d categories to choose from", len(opts))
		}
		by := map[string]tally.LedgerCategory{}
		for _, l := range ls {
			by[l.Name] = l
		}
		return by
	}
	by := category()
	for name, want := range map[string]string{
		"Sales 18%": "sales", "Purchase 18%": "purchase", "Output IGST": "gst_igst", "Input CGST": "gst_cgst",
		"Output SGST": "gst_sgst", "Local Buyer One": "debtor", "Delhi Hardware Ltd": "creditor",
		"Test Bank Current A/c": "bank", "Cash": "cash", "Promoter Capital": "capital",
		"Office Rent": "indirect_expense", "Profit & Loss A/c": "profit_loss",
	} {
		if c := by[name]; c.Category != want || c.Source != "rule" {
			t.Errorf("%s: %+v, want %s by rule", name, c, want)
		}
	}
	// A Duties & Taxes ledger of type Others matches no rule: a person must choose.
	tds := by["TDS Payable 194C"]
	if tds.Category != "" || tds.Source != "" {
		t.Fatalf("TDS Payable 194C: %+v, want no category", tds)
	}
	if err := e.svc.SetCategory(ctx, e.user, e.co.ID, tds.GUID, "tds"); err != nil {
		t.Fatal(err)
	}
	if c := category()["TDS Payable 194C"]; c.Category != "tds" || c.Source != "person" || c.ChosenBy != "Test Trainee" {
		t.Errorf("after choosing: %+v", c)
	}
	if err := e.svc.SetCategory(ctx, e.user, e.co.ID, tds.GUID, "not-a-category"); !errors.Is(err, tally.ErrNoCategory) {
		t.Errorf("unknown category: got %v", err)
	}
	if err := e.svc.SetCategory(ctx, e.user, e.co.ID, "no-such-guid", "tds"); !errors.Is(err, tally.ErrNoLedger) {
		t.Errorf("unknown ledger: got %v", err)
	}
	if n := e.count(t, `SELECT count(*) FROM audit_log WHERE entity = 'ledger_category'`); n != 1 {
		t.Errorf("%d category choices audited, want 1", n)
	}
}
