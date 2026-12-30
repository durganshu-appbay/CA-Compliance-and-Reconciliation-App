package annual

import (
	"testing"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/portal/itr"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tally"
)

// A small invented trial balance: sales 1,00,000.40, purchases 60,000, rent 10,000, bank 50,000.
var tb = tally.TrialBalance{Ledgers: []tally.TBRow{
	{Ledger: "Sales", PrimaryGroup: "Sales Accounts", Revenue: true, Months: []tally.TBMonth{{Closing: 10000040}}},
	{Ledger: "Purchases", PrimaryGroup: "Purchase Accounts", Revenue: true, Months: []tally.TBMonth{{Closing: -6000000}}},
	{Ledger: "Rent", PrimaryGroup: "Indirect Expenses", Revenue: true, Months: []tally.TBMonth{{Closing: -1000000}}},
	{Ledger: "Bank", PrimaryGroup: "Current Assets", Months: []tally.TBMonth{{Closing: -5000000}}},
	{Ledger: "Capital", PrimaryGroup: "Capital Account", Months: []tally.TBMonth{{Closing: 2000000}}},
}}

func TestITRThatAgreesWithTheBooksHasNoIssues(t *testing.T) {
	s := Summary{Rupees: map[string]int64{itr.RevenueFromOperations: 100000, itr.Purchases: 60000,
		itr.ProfitBeforeTax: 30000, itr.TotalAssets: 50000}}
	if got := compare(s, tb, "ITR"); len(got) != 0 {
		t.Errorf("issues = %+v", got)
	}
}

func TestITRFiguresThatDifferAreFound(t *testing.T) {
	s := Summary{Rupees: map[string]int64{itr.RevenueFromOperations: 99000, itr.Purchases: 60000, itr.TotalAssets: 55000}}
	got := compare(s, tb, "ITR")
	if len(got) != 2 {
		t.Fatalf("issues = %+v", got)
	}
	if got[0].Field != itr.RevenueFromOperations || got[0].Message != "Revenue from operations in the ITR differs by 1,000.40 from the books." {
		t.Errorf("revenue = %+v", got[0])
	}
	if got[1].Field != itr.TotalAssets || *got[1].Books != 5000000 || *got[1].Other != 5500000 {
		t.Errorf("assets = %+v", got[1])
	}
}

func TestRupeesRoundsHalfAwayFromZero(t *testing.T) {
	for p, want := range map[int64]int64{149: 1, 150: 2, -150: -2, -149: -1, 0: 0} {
		if got := rupees(p); got != want {
			t.Errorf("rupees(%d) = %d, want %d", p, got, want)
		}
	}
}
