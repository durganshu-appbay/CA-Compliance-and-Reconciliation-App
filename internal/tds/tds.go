// Package tds prepares the quarterly TDS statement Form 140 (old 26Q, Income-tax Act 2025, tax
// year 2026-27 onwards) from the books, checks the rate of each deduction, validates the file
// with the government's FVU when it is installed, and reconciles Form 168 (plan 2.3, 2.6).
//
// [ASSUMPTION] needs CA check:
//   - a credit to a ledger of the TDS category is tax deducted from the voucher's party; a debit to
//     it on a Payment voucher is tax paid to the government (a challan); other debits reverse a
//     deduction;
//   - the amount paid or credited is the voucher's expense lines (its debits other than the party,
//     bank, cash, GST and TDS), else the party's line plus the tax;
//   - challans pay the oldest deductions of the same TDS ledger first.
package tds

import (
	"fmt"
	"sort"
	"time"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/books"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/money"
)

// Deduction is tax deducted from a party.
type Deduction struct {
	VoucherID  int64
	Voucher    string // "Tally Journal 1, 02-04-2026"
	Date       time.Time
	Ledger     string // the TDS ledger
	LedgerGUID string
	Party      string
	PAN        string // "" when the party ledger has none
	Amount     money.Paise
	Tax        money.Paise
}

// Payment is tax paid to the government on a Payment voucher.
type Payment struct {
	VoucherID  int64
	Voucher    string
	Date       time.Time
	Ledger     string
	LedgerGUID string
	Amount     money.Paise
}

var notExpense = map[string]bool{"tds": true, "bank": true, "bank_od": true, "cash": true, "gst_igst": true,
	"gst_cgst": true, "gst_sgst": true, "gst_cess": true, "debtor": true, "creditor": true}

// Read finds the deductions and payments of TDS in vouchers. pans gives a ledger's PAN by name.
func Read(vs []books.Voucher, pans map[string]string) ([]Deduction, []Payment) {
	var ds []Deduction
	var ps []Payment
	for _, v := range vs {
		ref := fmt.Sprintf("Tally %s %s, %s", v.Type, v.Number, v.Date.Format("02-01-2006"))
		for _, l := range v.Lines {
			if l.Category != "tds" {
				continue
			}
			if v.BaseType == "Payment" && l.Amount < 0 {
				ps = append(ps, Payment{VoucherID: v.ID, Voucher: ref, Date: v.Date, Ledger: l.Ledger, LedgerGUID: l.GUID, Amount: -l.Amount})
				continue
			}
			var expense money.Paise
			for _, o := range v.Lines {
				if o.Amount < 0 && !o.IsParty && !notExpense[o.Category] {
					expense -= o.Amount
				}
			}
			if expense == 0 {
				expense = v.PartyAmount() + l.Amount
			}
			ds = append(ds, Deduction{VoucherID: v.ID, Voucher: ref, Date: v.Date, Ledger: l.Ledger, LedgerGUID: l.GUID,
				Party: v.Party, PAN: pans[v.Party], Amount: expense, Tax: l.Amount})
		}
	}
	return ds, ps
}

// Allocation is the part of a deduction one payment settled.
type Allocation struct {
	Deduction Deduction
	Payment   Payment
	Tax       money.Paise
}

// Allocate settles deductions with payments of the same TDS ledger, oldest first. It returns
// the allocations and the deductions (or parts) not yet paid.
func Allocate(ds []Deduction, ps []Payment) (alloc []Allocation, unpaid []Deduction) {
	byLedger := map[string][]Payment{}
	for _, p := range ps {
		byLedger[p.LedgerGUID] = append(byLedger[p.LedgerGUID], p)
	}
	for k := range byLedger {
		sort.SliceStable(byLedger[k], func(i, j int) bool { return byLedger[k][i].Date.Before(byLedger[k][j].Date) })
	}
	left := map[int64]money.Paise{} // payment voucher: amount not yet used
	for _, p := range ps {
		left[p.VoucherID] += p.Amount
	}
	sorted := append([]Deduction(nil), ds...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Date.Before(sorted[j].Date) })
	for _, d := range sorted {
		need := d.Tax
		for _, p := range byLedger[d.LedgerGUID] {
			if need <= 0 {
				break
			}
			if p.Date.Before(d.Date) || left[p.VoucherID] == 0 {
				continue
			}
			n := min(need, left[p.VoucherID])
			left[p.VoucherID] -= n
			need -= n
			alloc = append(alloc, Allocation{Deduction: d, Payment: p, Tax: n})
		}
		if need > 0 {
			u := d
			u.Tax = need
			unpaid = append(unpaid, u)
		}
	}
	return alloc, unpaid
}

// DeducteeKind says whether a PAN is an individual's or HUF's (4th letter P or H) or another's.
func DeducteeKind(pan string) string {
	if len(pan) == 10 && (pan[3] == 'P' || pan[3] == 'H') {
		return "individual_huf"
	}
	return "other"
}
