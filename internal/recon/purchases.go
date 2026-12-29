package recon

import (
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/books"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/money"
)

// Finding kinds of purchases against GSTR-2B.
const (
	KindITCDiffers       = "itc_differs"        // a matched document's figure differs
	KindITCNotIn2B       = "itc_not_in_2b"      // in the books, not in GSTR-2B
	KindITCNotInBooks    = "itc_not_in_books"   // in GSTR-2B, not in the books
	KindITCProbable      = "itc_probable_match" // the same supplier and tax, a different document number
	KindITCRejected      = "itc_rejected"       // in the books, rejected on the IMS dashboard
	KindITCNotAvailable  = "itc_not_available"  // in the books, but GSTR-2B says the ITC is not available
	KindITCTotalDiffers  = "itc_total_differs"
	KindITCUnregistered  = "itc_unregistered" // ITC in the books on a purchase from a party without a GSTIN
	probableMatchPercent = 50                 // the least pg_trgm similarity of numbers for a probable match
)

// PurchaseDoc is a purchase document on either side, with positive amounts.
type PurchaseDoc struct {
	SupplierGSTIN string
	Number        string
	Date          *time.Time
	Note          string // "" for an invoice, "C" or "D" for the supplier's credit or debit note
	Amounts       [5]money.Paise
	Source        string
	Rejected      bool   // GSTR-2B: rejected on the IMS dashboard
	ITCAvailable  string // GSTR-2B: Y, N or T
	ITCReason     string
}

var taxFields = []string{"taxable", "igst", "cgst", "sgst", "cess"}

// Purchases reads the purchase documents from the books. [ASSUMPTION] needs CA check:
//   - a Purchase voucher is the supplier's invoice; its number is the voucher's reference (the
//     supplier invoice number in Tally), else the voucher number;
//   - a Debit Note with a purchase line is a purchase return, matched to the supplier's credit
//     note; a Credit Note with a purchase line, to the supplier's debit note;
//   - amounts are the purchase lines (taxable) and the GST ledgers' lines.
func Purchases(vs []books.Voucher) (docs []PurchaseDoc, unregistered []PurchaseDoc) {
	for _, v := range vs {
		var note string
		sign := money.Paise(-1) // a purchase is a debit (negative)
		switch {
		case v.BaseType == "Purchase":
		case v.BaseType == "Debit Note" && v.Has("purchase"):
			note, sign = "C", 1
		case v.BaseType == "Credit Note" && v.Has("purchase"):
			note = "D"
		default:
			continue
		}
		number := strings.TrimSpace(v.Reference)
		if number == "" {
			number = v.Number
		}
		date := v.RefDate
		if date == nil {
			d := v.Date
			date = &d
		}
		d := PurchaseDoc{SupplierGSTIN: v.PartyGSTIN, Number: number, Date: date, Note: note,
			Amounts: [5]money.Paise{sign * v.Sum("purchase"), sign * v.Sum("gst_igst"), sign * v.Sum("gst_cgst"),
				sign * v.Sum("gst_sgst"), sign * v.Sum("gst_cess")},
			Source: fmt.Sprintf("Tally %s %s, %s (supplier's number %s)", v.Type, v.Number, v.Date.Format("02-01-2006"), number)}
		if v.PartyGSTIN == "" {
			if d.Amounts[1]+d.Amounts[2]+d.Amounts[3]+d.Amounts[4] != 0 {
				unregistered = append(unregistered, d)
			}
			continue
		}
		docs = append(docs, d)
	}
	return docs, unregistered
}

// normNumber is how document numbers are compared: upper case, letters and digits only, and
// leading zeros of each run of digits dropped ("inv/0042" and "INV-42" are the same).
func normNumber(s string) string {
	parts := strings.FieldsFunc(strings.ToUpper(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	for i, p := range parts {
		parts[i] = leadingZeros.ReplaceAllString(p, "${1}${2}")
	}
	return strings.Join(parts, "")
}

var leadingZeros = regexp.MustCompile(`(^|[^0-9])0+([0-9])`)

// Similarity scores two lists of numbers pairwise, in whole percent (pg_trgm in the database).
type Similarity func(left, right []string) (map[[2]int]int, error)

// ComparePurchases matches the books' purchase documents with GSTR-2B's, document by document.
// Matching is exact on supplier GSTIN, document kind and number (as normNumber reads it);
// what is left is paired when the supplier, kind and every amount agree and the numbers are at
// least 50% alike (a probable match); the rest is in one side only. Amounts compare to the paisa.
func ComparePurchases(bookDocs, unregistered, twoB []PurchaseDoc, sim Similarity) ([]Finding, error) {
	var out []Finding
	key := func(d PurchaseDoc) string { return d.SupplierGSTIN + "|" + d.Note + "|" + normNumber(d.Number) }
	label := func(d PurchaseDoc) string {
		kind := "invoice"
		switch d.Note {
		case "C":
			kind = "credit note"
		case "D":
			kind = "debit note"
		}
		return fmt.Sprintf("%s %s of %s", kind, d.Number, d.SupplierGSTIN)
	}
	inTwoB := map[string]int{}
	for i, d := range twoB {
		inTwoB[key(d)] = i
	}
	matchedTwoB := map[int]bool{}
	var leftBooks []PurchaseDoc
	for _, b := range bookDocs {
		i, ok := inTwoB[key(b)]
		if !ok || matchedTwoB[i] {
			leftBooks = append(leftBooks, b)
			continue
		}
		matchedTwoB[i] = true
		out = append(out, pairFindings(b, twoB[i], key(b), label(b))...)
	}
	var leftTwoB []int
	for i := range twoB {
		if !matchedTwoB[i] {
			leftTwoB = append(leftTwoB, i)
		}
	}

	// Probable matches: same supplier and kind, the same amounts, alike numbers.
	if len(leftBooks) > 0 && len(leftTwoB) > 0 {
		left := make([]string, len(leftBooks))
		for i, b := range leftBooks {
			left[i] = normNumber(b.Number)
		}
		right := make([]string, len(leftTwoB))
		for j, i := range leftTwoB {
			right[j] = normNumber(twoB[i].Number)
		}
		scores, err := sim(left, right)
		if err != nil {
			return nil, err
		}
		usedBooks, usedTwoB := map[int]bool{}, map[int]bool{}
		for bi, b := range leftBooks {
			for j, i := range leftTwoB {
				t := twoB[i]
				if usedTwoB[j] || t.SupplierGSTIN != b.SupplierGSTIN || t.Note != b.Note || t.Amounts != b.Amounts ||
					scores[[2]int{bi + 1, j + 1}] < probableMatchPercent {
					continue
				}
				usedBooks[bi], usedTwoB[j] = true, true
				tax := b.Amounts[1] + b.Amounts[2] + b.Amounts[3] + b.Amounts[4]
				out = append(out, Finding{Kind: KindITCProbable, Field: "number", Key: key(b), Books: &tax, Filed: &tax,
					BooksSource: b.Source, FiledSource: t.Source,
					Message: fmt.Sprintf("Probably the same document: the books have number %s, GSTR-2B has %s; every amount agrees.", b.Number, t.Number)})
				if f := availability(b, t, key(b), label(b)); f != nil {
					out = append(out, *f)
				}
				break
			}
		}
		var lb []PurchaseDoc
		for bi, b := range leftBooks {
			if !usedBooks[bi] {
				lb = append(lb, b)
			}
		}
		var lt []int
		for j, i := range leftTwoB {
			if !usedTwoB[j] {
				lt = append(lt, i)
			}
		}
		leftBooks, leftTwoB = lb, lt
	}

	for _, b := range leftBooks {
		tax := b.Amounts[1] + b.Amounts[2] + b.Amounts[3] + b.Amounts[4]
		out = append(out, Finding{Kind: KindITCNotIn2B, Field: "tax", Key: key(b), Books: &tax, BooksSource: b.Source,
			Message: fmt.Sprintf("The books take ITC of %s on %s, which is not in GSTR-2B.", tax, label(b))})
	}
	for _, i := range leftTwoB {
		t := twoB[i]
		if t.Rejected {
			continue // rejected and not in the books: nothing to do
		}
		tax := t.Amounts[1] + t.Amounts[2] + t.Amounts[3] + t.Amounts[4]
		out = append(out, Finding{Kind: KindITCNotInBooks, Field: "tax", Key: key(t), Filed: &tax, FiledSource: t.Source,
			Message: fmt.Sprintf("GSTR-2B has %s (tax %s), which is not in the books.", label(t), tax)})
	}
	for _, u := range unregistered {
		tax := u.Amounts[1] + u.Amounts[2] + u.Amounts[3] + u.Amounts[4]
		out = append(out, Finding{Kind: KindITCUnregistered, Field: "tax", Key: "|" + u.Note + "|" + normNumber(u.Number),
			Books: &tax, BooksSource: u.Source,
			Message: fmt.Sprintf("The books take ITC of %s on a purchase from a party with no GSTIN.", tax)})
	}

	// Month totals of ITC: the books against GSTR-2B's documents whose ITC is available.
	var bt, tt [5]money.Paise
	for _, b := range append(bookDocs, unregistered...) {
		s := money.Paise(1)
		if b.Note == "C" {
			s = -1
		}
		for i := 1; i < 5; i++ {
			bt[i] += s * b.Amounts[i]
		}
	}
	for _, t := range twoB {
		if t.Rejected || t.ITCAvailable == "N" {
			continue
		}
		s := money.Paise(1)
		if t.Note == "C" {
			s = -1
		}
		for i := 1; i < 5; i++ {
			tt[i] += s * t.Amounts[i]
		}
	}
	for i := 1; i < 5; i++ {
		if bt[i] != tt[i] {
			b, t := bt[i], tt[i]
			out = append(out, Finding{Kind: KindITCTotalDiffers, Field: taxFields[i], Key: "month", Books: &b, Filed: &t,
				BooksSource: "Books: purchases and notes of the month", FiledSource: "GSTR-2B: documents with ITC available",
				Message: fmt.Sprintf("Month's %s ITC differs by %s.", fieldLabels[taxFields[i]], abs(b-t))})
		}
	}
	return out, nil
}

// pairFindings compares two matched documents.
func pairFindings(b, t PurchaseDoc, key, label string) []Finding {
	var out []Finding
	if t.Rejected {
		tax := b.Amounts[1] + b.Amounts[2] + b.Amounts[3] + b.Amounts[4]
		return []Finding{{Kind: KindITCRejected, Field: "tax", Key: key, Books: &tax, BooksSource: b.Source, FiledSource: t.Source,
			Message: fmt.Sprintf("The books take ITC of %s on %s, which was rejected on the IMS dashboard.", tax, label)}}
	}
	for i, f := range taxFields {
		if b.Amounts[i] != t.Amounts[i] {
			bv, tv := b.Amounts[i], t.Amounts[i]
			out = append(out, Finding{Kind: KindITCDiffers, Field: f, Key: key, Books: &bv, Filed: &tv,
				BooksSource: b.Source, FiledSource: t.Source,
				Message: fmt.Sprintf("%s: %s differs by %s.", upperFirst(label), fieldLabels[f], abs(bv-tv))})
		}
	}
	if f := availability(b, t, key, label); f != nil {
		out = append(out, *f)
	}
	return out
}

func availability(b, t PurchaseDoc, key, label string) *Finding {
	if t.ITCAvailable != "N" {
		return nil
	}
	tax := b.Amounts[1] + b.Amounts[2] + b.Amounts[3] + b.Amounts[4]
	if tax == 0 {
		return nil
	}
	return &Finding{Kind: KindITCNotAvailable, Field: "tax", Key: key, Books: &tax, BooksSource: b.Source, FiledSource: t.Source,
		Message: fmt.Sprintf("The books take ITC of %s on %s, but GSTR-2B says it is not available (reason %s).", tax, label, t.ITCReason)}
}

func abs(p money.Paise) money.Paise {
	if p < 0 {
		return -p
	}
	return p
}

func upperFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
