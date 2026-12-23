// Package gstr1 builds GSTR-1 figures from the books and reads a GSTR-1 as filed on the GST
// portal, into the same shape so code can compare them (plan 2.3, 2.5).
//
// This slice covers B2B invoices and sales to unregistered customers (B2CS and B2CL taken
// together, by place of supply and rate). Other sections are reported as not compared.
// The mapping from Tally to GSTR-1 and the portal format: "needs CA check".
package gstr1

import (
	"time"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/money"
)

// Return is one GSTIN's GSTR-1 for one month, from either the books or the filed return.
type Return struct {
	GSTIN  string // empty for the books side
	Period string // "YYYY-MM"; empty for the books side
	B2B    []Invoice
	Unreg  map[UnregKey]*Amounts // sales to unregistered customers
	// UnregSources lists the vouchers behind each Unreg group (books side only).
	UnregSources map[UnregKey][]string
	Notes        []string // what could not be compared, in words
}

// Invoice is a B2B invoice: a sale to a GST-registered customer.
type Invoice struct {
	CustomerGSTIN string
	Number        string
	Date          time.Time
	Value         money.Paise // invoice value, tax included
	Amounts
	Source string // where it came from, e.g. "Tally voucher INV-2604-001"
}

// UnregKey groups sales to unregistered customers.
type UnregKey struct {
	POS    string // GST state code of the place of supply
	RateBP int64  // GST rate in basis points (18% = 1800)
}

// Amounts are the taxable value and the taxes.
type Amounts struct {
	Taxable, IGST, CGST, SGST, Cess money.Paise
}

func (a *Amounts) add(b Amounts) {
	a.Taxable += b.Taxable
	a.IGST += b.IGST
	a.CGST += b.CGST
	a.SGST += b.SGST
	a.Cess += b.Cess
}

func newReturn() Return { return Return{Unreg: map[UnregKey]*Amounts{}} }

func (r *Return) addUnreg(k UnregKey, a Amounts) {
	if r.Unreg[k] == nil {
		r.Unreg[k] = &Amounts{}
	}
	r.Unreg[k].add(a)
}
