package liability

import "github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/money"

// Taxes are the four GST heads: IGST, CGST, SGST/UTGST and cess.
type Taxes [4]money.Paise

const (
	igst = iota
	cgst
	sgst
	cess
)

// SetOff uses input tax credit against a month's GST, and returns the tax left to pay in cash and
// the credit left to carry forward. [ASSUMPTION] needs CA check; the order follows CGST Act
// section 49 and rule 88A:
//   - IGST credit pays IGST first, then CGST and SGST, and is used up before any CGST or SGST
//     credit; of the CGST and SGST that their own credits cannot cover, CGST is paid first;
//   - CGST credit pays CGST, then IGST; SGST credit pays SGST, then IGST; never each other;
//   - cess credit pays only cess.
func SetOff(liability, credit Taxes) (cash, left Taxes) {
	l, c := liability, credit
	use := func(from, to int, limit money.Paise) {
		n := min(c[from], l[to], limit)
		if n > 0 {
			c[from] -= n
			l[to] -= n
		}
	}
	const all = money.Paise(1<<62 - 1)
	// IGST credit: IGST, then what CGST and SGST credits cannot cover, then the rest.
	use(igst, igst, all)
	use(igst, cgst, max(0, l[cgst]-c[cgst]))
	use(igst, sgst, max(0, l[sgst]-c[sgst]))
	use(igst, cgst, all)
	use(igst, sgst, all)
	use(cgst, cgst, all)
	use(cgst, igst, all)
	use(sgst, sgst, all)
	use(sgst, igst, all)
	use(cess, cess, all)
	return l, c
}
