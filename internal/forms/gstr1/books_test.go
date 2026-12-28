package gstr1

import (
	"strings"
	"testing"
	"time"
)

func day(d int) time.Time { return time.Date(2026, 4, d, 0, 0, 0, 0, time.UTC) }

// aprilBooks are the invented company's April 2026 sales, as stored by the Tally pull.
var aprilBooks = []BookVoucher{
	{Number: "INV-2604-001", Date: day(3), PartyGSTIN: "29AABCK1234L1Z2", POS: "29", Lines: []BookLine{
		{Kind: "party", Amount: -11800000}, {Kind: "sales", Amount: 10000000}, {Kind: "igst", RateBP: 1800, Amount: 1800000}}},
	{Number: "INV-2604-002", Date: day(10), PartyGSTIN: "27AAFFP5678M1Z9", POS: "27", Lines: []BookLine{
		{Kind: "party", Amount: -5900000}, {Kind: "sales", Amount: 5000000},
		{Kind: "cgst", RateBP: 900, Amount: 450000}, {Kind: "sgst", RateBP: 900, Amount: 450000}}},
	{Number: "INV-2604-003", Date: day(15), POS: "27", Lines: []BookLine{
		{Kind: "party", Amount: -1050000}, {Kind: "sales", Amount: 1000000},
		{Kind: "cgst", RateBP: 250, Amount: 25000}, {Kind: "sgst", RateBP: 250, Amount: 25000}}},
	{Number: "INV-2604-004", Date: day(20), POS: "24", Lines: []BookLine{
		{Kind: "party", Amount: -2360000}, {Kind: "sales", Amount: 2000000}, {Kind: "igst", RateBP: 1800, Amount: 360000}}},
}

func TestFromBooks(t *testing.T) {
	r := FromBooks(aprilBooks)
	if len(r.Notes) != 0 {
		t.Errorf("notes = %q", r.Notes)
	}
	if len(r.B2B) != 2 {
		t.Fatalf("B2B = %+v", r.B2B)
	}
	want := Invoice{
		CustomerGSTIN: "27AAFFP5678M1Z9", Number: "INV-2604-002", Date: day(10),
		Value: 5900000, Amounts: Amounts{Taxable: 5000000, CGST: 450000, SGST: 450000},
		Source: "Tally voucher INV-2604-002",
	}
	if r.B2B[1] != want {
		t.Errorf("invoice = %+v\nwant %+v", r.B2B[1], want)
	}
	if a := r.Unreg[UnregKey{POS: "27", RateBP: 500}]; a == nil || *a != (Amounts{Taxable: 1000000, CGST: 25000, SGST: 25000}) {
		t.Errorf("unregistered 27 @ 5%% = %+v", a)
	}
	if a := r.Unreg[UnregKey{POS: "24", RateBP: 1800}]; a == nil || *a != (Amounts{Taxable: 2000000, IGST: 360000}) {
		t.Errorf("unregistered 24 @ 18%% = %+v", a)
	}
	if got := r.UnregSources[UnregKey{POS: "24", RateBP: 1800}]; len(got) != 1 || got[0] != "Tally voucher INV-2604-004" {
		t.Errorf("sources = %q", got)
	}
}

func TestFromBooksLeavesUnclearRatesUncompared(t *testing.T) {
	r := FromBooks([]BookVoucher{
		{Number: "MIX-1", Date: day(1), POS: "27", Lines: []BookLine{ // two rates on one invoice
			{Kind: "sales", Amount: 2000000},
			{Kind: "cgst", RateBP: 900, Amount: 90000}, {Kind: "sgst", RateBP: 900, Amount: 90000},
			{Kind: "cgst", RateBP: 250, Amount: 25000}, {Kind: "sgst", RateBP: 250, Amount: 25000}}},
		{Number: "NOTAX-1", Date: day(2), POS: "27", Lines: []BookLine{{Kind: "sales", Amount: 100000}}},
		{Number: "NOPOS-1", Date: day(3), Lines: []BookLine{
			{Kind: "sales", Amount: 100000}, {Kind: "igst", RateBP: 1800, Amount: 18000}}},
	})
	if len(r.Unreg) != 0 {
		t.Errorf("unregistered = %+v, want nothing guessed", r.Unreg)
	}
	if len(r.Notes) != 3 {
		t.Fatalf("notes = %q, want 3", r.Notes)
	}
	for i, num := range []string{"MIX-1", "NOTAX-1", "NOPOS-1"} {
		if !strings.Contains(r.Notes[i], num) {
			t.Errorf("note %d = %q, want it to name %s", i, r.Notes[i], num)
		}
	}
}

// TallyPrime 7.2 keeps the rate on the sales ledger (or stock item) and leaves the tax
// ledgers' own rate at 0, as in the recorded test company.
func TestFromBooksUsesTheSalesLineRate(t *testing.T) {
	r := FromBooks([]BookVoucher{
		{Number: "3", Date: day(1), POS: "27", Lines: []BookLine{
			{Kind: "party", Amount: -525000}, {Kind: "sales", RateBP: 500, Amount: 500000},
			{Kind: "cgst", Amount: 12500}, {Kind: "sgst", Amount: 12500}}},
		{Number: "TWO-RATES", Date: day(2), POS: "27", Lines: []BookLine{
			{Kind: "sales", RateBP: 500, Amount: 100000}, {Kind: "sales", RateBP: 1800, Amount: 100000},
			{Kind: "cgst", Amount: 11500}, {Kind: "sgst", Amount: 11500}}},
		{Number: "ZERO-TAX-RATE", Date: day(3), POS: "27", Lines: []BookLine{
			{Kind: "sales", Amount: 100000}, {Kind: "igst", Amount: 18000}}},
	})
	if a := r.Unreg[UnregKey{POS: "27", RateBP: 500}]; a == nil || *a != (Amounts{Taxable: 500000, CGST: 12500, SGST: 12500}) {
		t.Errorf("unregistered 27 @ 5%% = %+v", a)
	}
	if len(r.Unreg) != 1 {
		t.Errorf("unregistered = %+v, want only voucher 3", r.Unreg)
	}
	if len(r.Notes) != 2 || !strings.Contains(r.Notes[0], "TWO-RATES") || !strings.Contains(r.Notes[1], "ZERO-TAX-RATE") {
		t.Errorf("notes = %q, want the two-rate and the no-rate vouchers", r.Notes)
	}
}
