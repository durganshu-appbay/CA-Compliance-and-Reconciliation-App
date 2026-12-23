// Package recon reconciles the books against what was filed (plan 2.6). Code compares; the
// result is a list of findings that show both values, the difference and their sources, and
// say "differs by", never "wrong".
package recon

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/forms/gstr1"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/money"
)

// Finding kinds.
const (
	KindB2BDiffers      = "b2b_differs"
	KindB2BNotFiled     = "b2b_not_filed"
	KindB2BNotInBooks   = "b2b_not_in_books"
	KindUnregDiffers    = "unreg_differs"
	KindUnregNotFiled   = "unreg_not_filed"
	KindUnregNotInBooks = "unreg_not_in_books"
	KindTotalDiffers    = "total_differs"
	KindNote            = "note" // something that was not compared; check by hand
)

// Finding is one difference between the books and the filed return, or a note.
type Finding struct {
	Kind        string
	Field       string // taxable, igst, cgst, sgst, cess, value or date
	Key         string // the invoice ("GSTIN|NUMBER"), group ("POS|RATE_BP") or "month"
	Books       *money.Paise
	Filed       *money.Paise
	BooksSource string
	FiledSource string
	Message     string
}

var fieldLabels = map[string]string{
	"taxable": "taxable value", "igst": "IGST", "cgst": "CGST", "sgst": "SGST", "cess": "cess", "value": "invoice value",
}

type field struct {
	name string
	get  func(gstr1.Amounts) money.Paise
}

var amountFields = []field{
	{"taxable", func(a gstr1.Amounts) money.Paise { return a.Taxable }},
	{"igst", func(a gstr1.Amounts) money.Paise { return a.IGST }},
	{"cgst", func(a gstr1.Amounts) money.Paise { return a.CGST }},
	{"sgst", func(a gstr1.Amounts) money.Paise { return a.SGST }},
	{"cess", func(a gstr1.Amounts) money.Paise { return a.Cess }},
}

// Compare reconciles this slice's GSTR-1 sections. Matching is exact to the paisa. B2B invoices
// pair on customer GSTIN and invoice number, ignoring case and spaces; a different date is
// reported as a difference. "needs CA check".
func Compare(books, filed gstr1.Return) []Finding {
	var out []Finding
	out = append(out, compareB2B(books.B2B, filed.B2B)...)
	out = append(out, compareUnreg(books, filed)...)
	out = append(out, compareTotals(books, filed)...)
	for _, n := range append(slices.Clone(books.Notes), filed.Notes...) {
		out = append(out, Finding{Kind: KindNote, Field: "", Key: "", Message: n})
	}
	return out
}

func invoiceKey(inv gstr1.Invoice) string {
	num := strings.ToUpper(strings.Join(strings.Fields(inv.Number), ""))
	return strings.ToUpper(strings.TrimSpace(inv.CustomerGSTIN)) + "|" + num
}

func compareB2B(books, filed []gstr1.Invoice) []Finding {
	var out []Finding
	index := func(side string, invs []gstr1.Invoice) map[string]gstr1.Invoice {
		m := map[string]gstr1.Invoice{}
		for _, inv := range invs {
			k := invoiceKey(inv)
			if _, dup := m[k]; dup {
				out = append(out, Finding{Kind: KindNote, Key: k, Message: fmt.Sprintf(
					"B2B invoice %s (customer %s) appears more than once in the %s; only the first was compared. Check it by hand.",
					inv.Number, inv.CustomerGSTIN, side)})
				continue
			}
			m[k] = inv
		}
		return m
	}
	b, f := index("books", books), index("filed return", filed)

	keys := make([]string, 0, len(b)+len(f))
	for k := range b {
		keys = append(keys, k)
	}
	for k := range f {
		if _, ok := b[k]; !ok {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)

	for _, k := range keys {
		bi, inBooks := b[k]
		fi, inFiled := f[k]
		switch {
		case !inFiled:
			out = append(out, Finding{Kind: KindB2BNotFiled, Field: "value", Key: k, Books: ptr(bi.Value),
				BooksSource: bi.Source, Message: fmt.Sprintf(
					"B2B invoice %s (customer %s) is in the books for %s (%s) but not in the filed return.",
					bi.Number, bi.CustomerGSTIN, rupees(bi.Value), bi.Source)})
		case !inBooks:
			out = append(out, Finding{Kind: KindB2BNotInBooks, Field: "value", Key: k, Filed: ptr(fi.Value),
				FiledSource: fi.Source, Message: fmt.Sprintf(
					"B2B invoice %s (customer %s) is in the filed return for %s (%s) but not in the books.",
					fi.Number, fi.CustomerGSTIN, rupees(fi.Value), fi.Source)})
		default:
			what := fmt.Sprintf("B2B invoice %s (customer %s)", bi.Number, bi.CustomerGSTIN)
			if !bi.Date.Equal(fi.Date) {
				out = append(out, Finding{Kind: KindB2BDiffers, Field: "date", Key: k, BooksSource: bi.Source, FiledSource: fi.Source,
					Message: fmt.Sprintf("Date of %s differs: books %s (%s), filed %s (%s).", what,
						bi.Date.Format("02-01-2006"), bi.Source, fi.Date.Format("02-01-2006"), fi.Source)})
			}
			for _, fl := range amountFields {
				out = appendDiff(out, KindB2BDiffers, fl.name, k, what, fl.get(bi.Amounts), fl.get(fi.Amounts), bi.Source, fi.Source)
			}
			out = appendDiff(out, KindB2BDiffers, "value", k, what, bi.Value, fi.Value, bi.Source, fi.Source)
		}
	}
	return out
}

func compareUnreg(books, filed gstr1.Return) []Finding {
	keys := make([]gstr1.UnregKey, 0, len(books.Unreg)+len(filed.Unreg))
	for k := range books.Unreg {
		keys = append(keys, k)
	}
	for k := range filed.Unreg {
		if books.Unreg[k] == nil {
			keys = append(keys, k)
		}
	}
	slices.SortFunc(keys, func(a, b gstr1.UnregKey) int {
		if c := strings.Compare(a.POS, b.POS); c != 0 {
			return c
		}
		return int(a.RateBP - b.RateBP)
	})

	var out []Finding
	for _, k := range keys {
		key := k.POS + "|" + strconv.FormatInt(k.RateBP, 10)
		what := fmt.Sprintf("Sales to unregistered customers, place of supply %s, rate %s%%", k.POS, rate(k.RateBP))
		booksSrc := strings.Join(books.UnregSources[k], ", ")
		filedSrc := "Filed GSTR-1, B2CS and B2CL"
		b, f := books.Unreg[k], filed.Unreg[k]
		switch {
		case f == nil:
			out = append(out, Finding{Kind: KindUnregNotFiled, Field: "taxable", Key: key, Books: ptr(b.Taxable), BooksSource: booksSrc,
				Message: fmt.Sprintf("%s: taxable value %s in the books (%s), nothing in the filed return.", what, rupees(b.Taxable), booksSrc)})
		case b == nil:
			out = append(out, Finding{Kind: KindUnregNotInBooks, Field: "taxable", Key: key, Filed: ptr(f.Taxable), FiledSource: filedSrc,
				Message: fmt.Sprintf("%s: taxable value %s in the filed return, nothing in the books.", what, rupees(f.Taxable))})
		default:
			for _, fl := range amountFields {
				out = appendDiff(out, KindUnregDiffers, fl.name, key, what, fl.get(*b), fl.get(*f), booksSrc, filedSrc)
			}
		}
	}
	return out
}

func compareTotals(books, filed gstr1.Return) []Finding {
	total := func(r gstr1.Return) gstr1.Amounts {
		var t gstr1.Amounts
		for _, inv := range r.B2B {
			t = plus(t, inv.Amounts)
		}
		for _, a := range r.Unreg {
			t = plus(t, *a)
		}
		return t
	}
	b, f := total(books), total(filed)
	var out []Finding
	for _, fl := range amountFields {
		out = appendDiff(out, KindTotalDiffers, fl.name, "month", "Month total (B2B and unregistered sales)",
			fl.get(b), fl.get(f), "Tally sales vouchers", "Filed GSTR-1, B2B, B2CS and B2CL")
	}
	return out
}

func plus(a, b gstr1.Amounts) gstr1.Amounts {
	return gstr1.Amounts{Taxable: a.Taxable + b.Taxable, IGST: a.IGST + b.IGST, CGST: a.CGST + b.CGST,
		SGST: a.SGST + b.SGST, Cess: a.Cess + b.Cess}
}

// appendDiff adds a finding when the two amounts differ.
func appendDiff(out []Finding, kind, fieldName, key, what string, books, filed money.Paise, booksSrc, filedSrc string) []Finding {
	if books == filed {
		return out
	}
	diff := books - filed
	if diff < 0 {
		diff = -diff
	}
	label := fieldLabels[fieldName]
	return append(out, Finding{
		Kind: kind, Field: fieldName, Key: key, Books: ptr(books), Filed: ptr(filed),
		BooksSource: booksSrc, FiledSource: filedSrc,
		Message: fmt.Sprintf("%s: %s differs by %s. Books %s (%s), filed %s (%s).",
			what, label, rupees(diff), rupees(books), booksSrc, rupees(filed), filedSrc),
	})
}

func rupees(p money.Paise) string { return "₹" + p.String() }

// rate shows basis points as a percentage: 1800 -> "18", 250 -> "2.5".
func rate(bp int64) string {
	s := money.Paise(bp).String()
	s = strings.TrimSuffix(strings.TrimSuffix(s, "0"), ".0")
	return strings.TrimSuffix(s, ".")
}

func ptr(p money.Paise) *money.Paise { return &p }
