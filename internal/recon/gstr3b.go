package recon

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/forms"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/money"
)

// Finding kinds of a prepared form against the filed return or against the books now.
const (
	KindReturnDiffers   = "return_differs"   // a cell of the prepared and the filed GSTR-3B differ
	KindReturnNotFiled  = "return_not_filed" // a prepared cell with an amount is not in the filed GSTR-3B
	KindPreparedDiffers = "prepared_differs" // a prepared figure differs from the books now
)

// FiledCell is a cell read from the filed GSTR-3B PDF. Paise is nil when it was blank.
type FiledCell struct {
	Table, Row, Column, Place, Label string
	Paise                            *money.Paise
}

var placeCode = regexp.MustCompile(`^([0-9]{2})`)

// filedKey is the prepared form's key of a filed cell: "table|row|column", and "|NN" (the place
// of supply's state code) in Table 3.2.
func filedKey(c FiledCell) string {
	k := c.Table + "|" + c.Row + "|" + c.Column
	if c.Place != "" {
		if m := placeCode.FindStringSubmatch(strings.TrimSpace(c.Place)); m != nil {
			return k + "|" + m[1]
		}
		return k + "|" + c.Place
	}
	return k
}

// CompareGSTR3B compares the prepared GSTR-3B with the filed one, cell by cell. A cell blank on
// either side is not compared but noted; a prepared cell missing from the filed return counts as
// not filed when it holds an amount (and is noted when it is 0). [ASSUMPTION] needs CA check.
func CompareGSTR3B(prepared []forms.Field, filed []FiledCell) []Finding {
	byKey := map[string]FiledCell{}
	for _, c := range filed {
		byKey[filedKey(c)] = c
	}
	var out []Finding
	seen := map[string]bool{}
	for _, p := range prepared {
		if !strings.Contains(p.Key, "|") || strings.HasPrefix(p.Key, "pmt06|") {
			continue
		}
		seen[p.Key] = true
		c, ok := byKey[p.Key]
		where := "Table " + strings.ReplaceAll(strings.SplitN(p.Key, "|", 2)[0], "|", " ")
		booksSrc := "Prepared GSTR-3B: " + p.Label
		switch {
		case !ok && p.Paise != nil && *p.Paise != 0:
			out = append(out, Finding{Kind: KindReturnNotFiled, Field: column(p.Key), Key: p.Key, Books: p.Paise,
				BooksSource: booksSrc, Message: fmt.Sprintf("%s: the prepared return has %s, the filed GSTR-3B has no such cell.", p.Label, *p.Paise)})
		case !ok:
		case p.Paise == nil || c.Paise == nil:
			side := "prepared"
			if p.Paise != nil {
				side = "filed"
			}
			out = append(out, Finding{Kind: KindNote, Key: p.Key,
				Message: fmt.Sprintf("%s (%s) is blank in the %s return, so it was not compared.", p.Label, where, side)})
		case *p.Paise != *c.Paise:
			out = append(out, Finding{Kind: KindReturnDiffers, Field: column(p.Key), Key: p.Key, Books: p.Paise, Filed: c.Paise,
				BooksSource: booksSrc, FiledSource: "Filed GSTR-3B PDF: " + strings.TrimSpace(c.Label+" "+c.Place),
				Message: fmt.Sprintf("%s differs by %s.", p.Label, abs(*p.Paise-*c.Paise))})
		}
	}
	// Places of supply in the filed Table 3.2 that the prepared return does not have.
	var extra []string
	for k, c := range byKey {
		if c.Table == "3.2" && !seen[k] && c.Paise != nil && *c.Paise != 0 {
			extra = append(extra, k)
		}
	}
	sort.Strings(extra)
	for _, k := range extra {
		c := byKey[k]
		out = append(out, Finding{Kind: KindReturnDiffers, Field: c.Column, Key: k, Filed: c.Paise,
			FiledSource: "Filed GSTR-3B PDF: " + c.Label + " " + c.Place,
			Message:     fmt.Sprintf("The filed Table 3.2 has %s for %s, which the prepared return does not have.", *c.Paise, c.Place)})
	}
	return out
}

// ComparePrepared is the backward check: each figure of a prepared form recalculated from the
// books as they are now. Fields entered by hand and derived fields are not recalculated.
func ComparePrepared(stored []forms.Field, enteredByHand map[string]bool, now forms.Form) []Finding {
	var out []Finding
	for _, s := range stored {
		if enteredByHand[s.Key] || len(s.Inputs) > 0 {
			continue
		}
		n := now.Value(s.Key)
		found := false
		for _, f := range now.Fields {
			if f.Key == s.Key {
				found = true
			}
		}
		switch {
		case !found && s.Paise != nil && *s.Paise != 0:
			out = append(out, Finding{Kind: KindPreparedDiffers, Field: column(s.Key), Key: s.Key, Filed: s.Paise,
				FiledSource: "Prepared form: " + s.Label, Message: fmt.Sprintf("%s: the books now give no figure; the prepared form has %s.", s.Label, *s.Paise)})
		case !found:
		case s.Paise == nil && n == nil:
		case s.Paise == nil || n == nil:
			out = append(out, Finding{Kind: KindNote, Key: s.Key,
				Message: fmt.Sprintf("%s is blank on one side, so it was not recalculated.", s.Label)})
		case *s.Paise != *n:
			out = append(out, Finding{Kind: KindPreparedDiffers, Field: column(s.Key), Key: s.Key, Books: n, Filed: s.Paise,
				BooksSource: "The books now", FiledSource: "Prepared form: " + s.Label,
				Message: fmt.Sprintf("%s differs by %s from the books now: they changed after the form was prepared.", s.Label, abs(*s.Paise-*n))})
		}
	}
	// Figures the books now give that the prepared form does not have.
	for _, f := range now.Fields {
		has := false
		for _, s := range stored {
			if s.Key == f.Key {
				has = true
			}
		}
		if !has && f.Paise != nil && *f.Paise != 0 && len(f.Inputs) == 0 {
			out = append(out, Finding{Kind: KindPreparedDiffers, Field: column(f.Key), Key: f.Key, Books: f.Paise,
				BooksSource: "The books now", Message: fmt.Sprintf("%s: the books now give %s, which the prepared form does not have.", f.Label, *f.Paise)})
		}
	}
	return out
}

// column is the last part of a key that names a column (taxable, igst, ...), else the key.
func column(key string) string {
	parts := strings.Split(key, "|")
	for i := len(parts) - 1; i >= 0; i-- {
		if _, ok := fieldLabels[parts[i]]; ok {
			return parts[i]
		}
	}
	return parts[len(parts)-1]
}
