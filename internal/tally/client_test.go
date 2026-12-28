package tally_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/money"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tally"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tally/tallytest"
)

// The replies were recorded from TallyPrime 7.2 with the invented company (tools/tallyrecord).
const company = "Test Softworks Pvt Ltd"

func client(t *testing.T) (*tally.Client, *tallytest.Fake) {
	t.Helper()
	fake := tallytest.New()
	t.Cleanup(fake.Close)
	return tally.NewClient(fake.URL), fake
}

func day(s string) time.Time {
	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return d
}

func rupees(s string) money.Paise {
	p, err := money.Parse(s)
	if err != nil {
		panic(err)
	}
	return p
}

func TestCompanies(t *testing.T) {
	c, _ := client(t)
	got, err := c.Companies(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := tally.Company{Name: company, GUID: "6f6dba9d-b9fe-482f-b6bc-5e971f515371", State: "Maharashtra",
		BooksFrom: day("2026-04-01"), VoucherMark: 19}
	if len(got) != 1 || got[0] != want {
		t.Errorf("got %+v, want [%+v]", got, want)
	}
}

// Tally writes "&#4; Primary" for the top of the group tree; XML does not allow &#4;.
func TestGroupsReadDespiteTallysControlCharacter(t *testing.T) {
	c, _ := client(t)
	groups, err := c.Groups(context.Background(), company)
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]tally.Group{}
	for _, g := range groups {
		by[g.Name] = g
	}
	if len(by) != 29 {
		t.Errorf("got %d groups, want Tally's 28 and Mumbai Customers", len(by))
	}
	if g := by["Capital Account"]; g.Parent != "" || g.PrimaryGroup != "Capital Account" || g.IsRevenue {
		t.Errorf("Capital Account: %+v", g)
	}
	if g := by["Mumbai Customers"]; g.Parent != "Sundry Debtors" || g.PrimaryGroup != "Sundry Debtors" {
		t.Errorf("Mumbai Customers: %+v", g)
	}
	if g := by["Sales Accounts"]; !g.IsRevenue {
		t.Errorf("Sales Accounts should be a revenue group: %+v", g)
	}
}

func TestLedgers(t *testing.T) {
	c, _ := client(t)
	ledgers, err := c.Ledgers(context.Background(), company)
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]tally.Ledger{}
	for _, l := range ledgers {
		by[l.Name] = l
	}
	if len(by) != 22 {
		t.Errorf("got %d ledgers, want 22", len(by))
	}
	check := func(name string, ok func(tally.Ledger) bool) {
		t.Helper()
		if l, found := by[name]; !found || !ok(l) {
			t.Errorf("%s: %+v", name, l)
		}
	}
	// The party's GSTIN is in its dated registration details, not a ledger field.
	check("Sample Traders", func(l tally.Ledger) bool {
		return l.GSTIN == "29AAACT5678R1Z2" && l.GSTRegType == "Regular" && l.State == "Karnataka" &&
			l.PrimaryGroup == "Sundry Debtors" && l.BillWise
	})
	check("Local Buyer One", func(l tally.Ledger) bool {
		return l.Parent == "Mumbai Customers" && l.PrimaryGroup == "Sundry Debtors" && l.GSTIN == "27AABCL1111A1ZG"
	})
	check("Walk-in Customer", func(l tally.Ledger) bool {
		return l.GSTIN == "" && l.GSTRegType == "Unregistered/Consumer" && l.State == "Maharashtra"
	})
	check("Contractor Services", func(l tally.Ledger) bool { return l.PAN == "AAAPC4444D" })
	check("Test Bank Current A/c", func(l tally.Ledger) bool {
		return l.Opening == rupees("-500000") && l.PrimaryGroup == "Bank Accounts"
	})
	check("Promoter Capital", func(l tally.Ledger) bool { return l.Opening == rupees("500000") })
	check("Output IGST", func(l tally.Ledger) bool { return l.TaxType == "GST" && l.DutyHead == "IGST" })
	check("Output SGST", func(l tally.Ledger) bool { return l.DutyHead == "SGST/UTGST" })
	check("TDS Payable 194C", func(l tally.Ledger) bool { return l.TaxType == "Others" })
	check("Profit & Loss A/c", func(l tally.Ledger) bool { return l.Parent == "" })
	// The rate lives in the sales ledger's GST details, by duty head.
	check("Sales 18%", func(l tally.Ledger) bool {
		return len(l.GSTRates) == 1 && l.GSTRates[0] == tally.GSTRate{From: day("2026-04-01"), Taxability: "Taxable",
			IGST: 1800, CGST: 900, SGST: 900}
	})
	check("Sales 5%", func(l tally.Ledger) bool { return len(l.GSTRates) == 1 && l.GSTRates[0].IGST == 500 })
	check("Cash", func(l tally.Ledger) bool { return len(l.GSTRates) == 0 })
}

func TestStockItems(t *testing.T) {
	c, _ := client(t)
	items, err := c.StockItems(context.Background(), company)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("got %d stock items, want 1", len(items))
	}
	it := items[0]
	if it.Name != "Test Widget" || it.Unit != "Nos" || it.Parent != "" || len(it.GSTRates) != 1 ||
		it.GSTRates[0].HSN != "99999999" || it.GSTRates[0].IGST != 1800 {
		t.Errorf("got %+v", it)
	}
}

func TestVouchersOfAMonth(t *testing.T) {
	c, _ := client(t)
	vs, err := c.Vouchers(context.Background(), company, day("2026-04-01"), day("2026-05-01"), 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(vs) != 12 {
		t.Fatalf("got %d April vouchers, want 12", len(vs))
	}
	types := map[string]int{}
	by := map[string]tally.Voucher{}
	for _, v := range vs {
		types[v.BaseType]++
		by[v.BaseType+" "+v.Number] = v
		if v.Date.Before(day("2026-04-01")) || !v.Date.Before(day("2026-05-01")) {
			t.Errorf("%s %s is dated %s, outside April", v.Type, v.Number, v.Date)
		}
		// Every voucher balances, to the paisa.
		var sum money.Paise
		for _, l := range v.Lines {
			sum += l.Amount
		}
		if sum != 0 {
			t.Errorf("%s %s: lines add up to %s, not zero", v.Type, v.Number, sum)
		}
	}
	want := map[string]int{"Sales": 4, "Purchase": 3, "Journal": 1, "Receipt": 1, "Payment": 2, "Contra": 1}
	for k, n := range want {
		if types[k] != n {
			t.Errorf("%d %s vouchers, want %d", types[k], k, n)
		}
	}

	// An item invoice: the sales line is in ALLLEDGERENTRIES too, and the stock line is read.
	s4 := by["Sales 4"]
	if s4.PartyName != "Local Buyer One" || s4.PartyGSTIN != "27AABCL1111A1ZG" || s4.PlaceOfSupply != "Maharashtra" ||
		len(s4.Lines) != 4 || len(s4.Items) != 1 {
		t.Fatalf("Sales 4: %+v", s4)
	}
	if it := s4.Items[0]; it != (tally.ItemLine{Item: "Test Widget", Quantity: "10 Nos", Rate: "1500.00/Nos",
		Amount: rupees("15000"), Ledger: "Sales 18%"}) {
		t.Errorf("Sales 4 stock line: %+v", it)
	}
	if l := s4.Lines[0]; l.Ledger != "Local Buyer One" || l.Amount != rupees("-17700") || len(l.Bills) != 1 ||
		l.Bills[0].Name != "4" || l.Bills[0].Type != "New Ref" || l.Bills[0].Amount != rupees("-17700") {
		t.Errorf("Sales 4 party line: %+v", l)
	}
	if p := by["Purchase 3"]; p.Reference != "DHL/56" || !p.ReferenceDate.Equal(day("2026-04-02")) || p.Items[0].Amount != rupees("-18000") {
		t.Errorf("Purchase 3: %+v", p)
	}
	if r := by["Receipt 1"]; r.Lines[1].Bills[0].Type != "Agst Ref" || r.Lines[1].Bills[0].Name != "1" {
		t.Errorf("Receipt 1: %+v", r)
	}
	if v := by["Sales 1"]; v.GUID != "6f6dba9d-b9fe-482f-b6bc-5e971f515371-00000001" || v.MasterID != 1 || v.AlterID != 1 ||
		v.Cancelled || v.Optional {
		t.Errorf("Sales 1: %+v", v)
	}
}

func TestChangedVouchersAndIDs(t *testing.T) {
	c, fake := client(t)
	fake.SetState(tallytest.Changed)
	ctx := context.Background()
	vs, err := c.Vouchers(ctx, company, day("2026-04-01"), day("2027-04-01"), 19)
	if err != nil {
		t.Fatal(err)
	}
	if len(vs) != 1 || vs[0].Number != "5" || vs[0].AlterID != 23 || vs[0].Lines[1].Amount != rupees("32000") {
		t.Errorf("changed vouchers: %+v", vs)
	}
	ids, err := c.VoucherIDs(ctx, company, day("2026-04-01"), day("2027-04-01"))
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 18 {
		t.Errorf("got %d voucher IDs, want 18 (one of 19 was deleted)", len(ids))
	}
}

func TestDateLimitsMustBeTheFirstOfAMonth(t *testing.T) {
	c, _ := client(t)
	if _, err := c.Vouchers(context.Background(), company, day("2026-04-01"), day("2026-04-30"), 0); err == nil {
		t.Error("a limit on the 30th was accepted; Educational Mode Tally reads only the 1st, 2nd and 31st")
	}
}

func TestUnreachableTally(t *testing.T) {
	_, err := tally.NewClient("http://127.0.0.1:1").Companies(context.Background())
	if !errors.Is(err, tally.ErrUnreachable) {
		t.Errorf("got %v, want ErrUnreachable", err)
	}
}
