// Package forms holds what every prepared form is made of (plan 2.3): fields that each record
// their value, where it came from and how it was worked out. Builders for each form live in
// sub-packages (gstr1, gstr3b); package prepare stores and serves them.
//
// A field the app cannot work out has no value (Paise nil): it is never guessed, the screen
// highlights it and a person enters it. A derived field adds (or subtracts) other fields; it has
// a value only when every field it uses has one.
package forms

import (
	"strconv"
	"strings"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/money"
)

// Field is one figure of a form.
type Field struct {
	Key     string // unique in the form, such as "3.1|a|igst"
	Section string // the heading it is shown under
	Label   string
	Paise   *money.Paise
	Formula string   // how it was worked out, in words
	Inputs  []string // for a derived field: the keys it adds; "-key" subtracts
	Sources []Source // the entries it came from
}

// Source is one entry a field's value came from.
type Source struct {
	Ref       string `json:"ref"`                 // such as "Tally Sales 5, 01-05-2026" or "GSTR-2B itcavl nonrevsup"
	VoucherID int64  `json:"voucherId,omitempty"` // the book voucher, when it is one
	Paise     int64  `json:"paise"`
}

// Form is a prepared form before it is stored.
type Form struct {
	Fields []Field
	Output any      // the portal file's content, when it is built at preparation
	Notes  []string // what was not prepared, in words
}

// Value returns a field's value (nil when blank or absent).
func (f *Form) Value(key string) *money.Paise {
	for i := range f.Fields {
		if f.Fields[i].Key == key {
			return f.Fields[i].Paise
		}
	}
	return nil
}

// Derive works out every derived field from the fields it uses, in order, and returns the keys
// whose value changed.
func Derive(fields []Field) []string {
	index := map[string]int{}
	for i, f := range fields {
		index[f.Key] = i
	}
	var changed []string
	for i := range fields {
		f := &fields[i]
		if len(f.Inputs) == 0 {
			continue
		}
		var sum money.Paise
		ok := true
		for _, in := range f.Inputs {
			key, sign := strings.TrimPrefix(in, "-"), money.Paise(1)
			if strings.HasPrefix(in, "-") {
				sign = -1
			}
			j, found := index[key]
			if !found || fields[j].Paise == nil {
				ok = false
				break
			}
			sum += sign * *fields[j].Paise
		}
		var v *money.Paise
		if ok {
			v = &sum
		}
		if !same(f.Paise, v) {
			changed = append(changed, f.Key)
		}
		f.Paise = v
	}
	return changed
}

func same(a, b *money.Paise) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// Amount is paise written in a portal JSON file as rupees with two decimals, such as 1234.50.
// It is written from the digits, never through floating point.
type Amount money.Paise

func (a Amount) MarshalJSON() ([]byte, error) {
	p := int64(a)
	sign := ""
	if p < 0 {
		sign, p = "-", -p
	}
	return []byte(sign + strconv.FormatInt(p/100, 10) + "." + pad2(p%100)), nil
}

// Rate is a GST rate in basis points, written as a percentage such as 18 or 0.25.
type Rate int64

func (r Rate) MarshalJSON() ([]byte, error) {
	if r%100 == 0 {
		return []byte(strconv.FormatInt(int64(r)/100, 10)), nil
	}
	return []byte(strconv.FormatInt(int64(r)/100, 10) + "." + pad2(int64(r)%100)), nil
}

func pad2(n int64) string {
	if n < 10 {
		return "0" + strconv.FormatInt(n, 10)
	}
	return strconv.FormatInt(n, 10)
}

// P is a helper for a known value.
func P(p money.Paise) *money.Paise { return &p }
