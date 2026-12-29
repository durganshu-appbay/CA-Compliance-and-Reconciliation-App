package gstr1

import (
	"slices"
	"time"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/books"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/money"
)

// BookVoucher is a stored Tally sales voucher (see internal/tally).
type BookVoucher struct {
	Number     string
	Date       time.Time
	PartyGSTIN string // empty for an unregistered customer
	POS        string // GST state code of the place of supply; empty if unknown
	Lines      []BookLine
}

// BookLine is a voucher line: kind is sales, igst, cgst, sgst, cess, party or other.
// RateBP is the GST rate in basis points (18% = 1800): on a sales line, the rate Tally holds
// for the sales ledger or its stock items; on a tax line, the tax ledger's own rate, which
// TallyPrime 7.2 leaves at 0. Credits are positive.
type BookLine struct {
	Kind   string
	RateBP int64
	Amount money.Paise
}

// FromBooks builds this slice's GSTR-1 sections from the books. "needs CA check":
//   - a voucher with a customer GSTIN is a B2B invoice; its value is the party line;
//   - any other voucher is a sale to an unregistered customer, grouped by place of supply and
//     GST rate. The rate is the sales lines' rate; when they have none, the IGST ledger's rate,
//     or the CGST plus SGST ledgers' rates. A voucher with no clear single rate, or no place of
//     supply, is not guessed: it becomes a note.
func FromBooks(vouchers []BookVoucher) Return {
	r := newReturn()
	r.UnregSources = map[UnregKey][]string{}
	for _, v := range vouchers {
		var a Amounts
		var value money.Paise
		var sales, igst, cgst, sgst []int64
		for _, l := range v.Lines {
			switch l.Kind {
			case "sales":
				a.Taxable += l.Amount
				if l.RateBP != 0 {
					sales = addRate(sales, l.RateBP)
				}
			case "igst":
				a.IGST += l.Amount
				igst = addRate(igst, l.RateBP)
			case "cgst":
				a.CGST += l.Amount
				cgst = addRate(cgst, l.RateBP)
			case "sgst":
				a.SGST += l.Amount
				sgst = addRate(sgst, l.RateBP)
			case "cess":
				a.Cess += l.Amount
			case "party":
				value -= l.Amount // the customer's debit is negative
			}
		}
		source := "Tally voucher " + v.Number

		if v.PartyGSTIN != "" {
			r.B2B = append(r.B2B, Invoice{CustomerGSTIN: v.PartyGSTIN, Number: v.Number, Date: v.Date,
				Value: value, Amounts: a, Source: source})
			continue
		}

		var rate int64
		switch {
		case len(sales) == 1:
			rate = sales[0]
		case len(sales) > 1:
			rate = 0
		case len(igst) == 1 && len(cgst) == 0 && len(sgst) == 0:
			rate = igst[0]
		case len(igst) == 0 && len(cgst) == 1 && len(sgst) == 1:
			rate = cgst[0] + sgst[0]
		}
		if rate == 0 {
			r.Notes = append(r.Notes, source+" (unregistered customer) has no single GST rate, so it was not compared. Check it by hand.")
			continue
		}
		if v.POS == "" {
			r.Notes = append(r.Notes, source+" (unregistered customer) has no place of supply, so it was not compared. Check it by hand.")
			continue
		}
		k := UnregKey{POS: v.POS, RateBP: rate}
		r.addUnreg(k, a)
		r.UnregSources[k] = append(r.UnregSources[k], source)
	}
	return r
}

func addRate(rates []int64, r int64) []int64 {
	if slices.Contains(rates, r) {
		return rates
	}
	return append(rates, r)
}

// Sales turns the books' sales vouchers into BookVouchers: a line's kind comes from its ledger's
// category, and a sales line carries the rate the books loader found for it.
func Sales(vs []books.Voucher) []BookVoucher {
	kinds := map[string]string{"sales": "sales", "gst_igst": "igst", "gst_cgst": "cgst", "gst_sgst": "sgst", "gst_cess": "cess"}
	var out []BookVoucher
	for _, v := range vs {
		if v.BaseType != "Sales" {
			continue
		}
		bv := BookVoucher{Number: v.Number, Date: v.Date, PartyGSTIN: v.PartyGSTIN, POS: v.POS}
		for _, l := range v.Lines {
			line := BookLine{Kind: "other", Amount: l.Amount}
			if k, ok := kinds[l.Category]; ok {
				line.Kind = k
			}
			if l.IsParty {
				line.Kind = "party"
			}
			if line.Kind == "sales" {
				line.RateBP = l.RateBP
			}
			bv.Lines = append(bv.Lines, line)
		}
		out = append(out, bv)
	}
	return out
}
