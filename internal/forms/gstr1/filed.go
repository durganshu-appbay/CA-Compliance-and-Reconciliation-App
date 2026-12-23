package gstr1

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/money"
)

// Portal JSON, as far as this slice reads it. Amounts are JSON numbers; they are read as
// text (json.Number) and converted to paise exactly, never through floating point.
type filedJSON struct {
	GSTIN string `json:"gstin"`
	FP    string `json:"fp"` // return period, "MMYYYY"
	B2B   []struct {
		CTIN string         `json:"ctin"`
		Inv  []filedInvoice `json:"inv"`
	} `json:"b2b"`
	B2CL []struct {
		POS string         `json:"pos"`
		Inv []filedInvoice `json:"inv"`
	} `json:"b2cl"`
	B2CS []struct {
		POS string `json:"pos"`
		filedAmounts
	} `json:"b2cs"`
}

type filedInvoice struct {
	Num  string      `json:"inum"`
	Date string      `json:"idt"` // "DD-MM-YYYY"
	Val  json.Number `json:"val"`
	Itms []struct {
		Det filedAmounts `json:"itm_det"`
	} `json:"itms"`
}

type filedAmounts struct {
	Rt    json.Number `json:"rt"`
	Txval json.Number `json:"txval"`
	Iamt  json.Number `json:"iamt"`
	Camt  json.Number `json:"camt"`
	Samt  json.Number `json:"samt"`
	Csamt json.Number `json:"csamt"`
}

// Top-level keys that are compared, or that hold no supplies.
var (
	comparedKeys = []string{"gstin", "fp", "b2b", "b2cl", "b2cs"}
	metaKeys     = []string{"gt", "cur_gt", "version", "hash", "filing_typ", "fil_dt", "chksum"}
	gstinRe      = regexp.MustCompile(`^[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z][1-9A-Z]Z[0-9A-Z]$`)
	fpRe         = regexp.MustCompile(`^(0[1-9]|1[0-2])[0-9]{4}$`)
)

// ParseFiled reads a GSTR-1 JSON as downloaded from the GST portal.
func ParseFiled(data []byte) (Return, error) {
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(data, &keys); err != nil {
		return Return{}, fmt.Errorf("gstr1: not a GSTR-1 JSON file: %w", err)
	}
	var f filedJSON
	if err := json.Unmarshal(data, &f); err != nil {
		return Return{}, fmt.Errorf("gstr1: not a GSTR-1 JSON file: %w", err)
	}
	f.GSTIN = strings.ToUpper(strings.TrimSpace(f.GSTIN))
	if !gstinRe.MatchString(f.GSTIN) {
		return Return{}, fmt.Errorf("gstr1: GSTIN %q is not valid", f.GSTIN)
	}
	if !fpRe.MatchString(f.FP) {
		return Return{}, fmt.Errorf("gstr1: return period %q is not MMYYYY", f.FP)
	}

	r := newReturn()
	r.GSTIN, r.Period = f.GSTIN, f.FP[2:]+"-"+f.FP[:2]

	for _, c := range f.B2B {
		for _, in := range c.Inv {
			inv, err := in.parse()
			if err != nil {
				return Return{}, err
			}
			inv.CustomerGSTIN = strings.ToUpper(strings.TrimSpace(c.CTIN))
			inv.Source = "Filed GSTR-1, B2B, invoice " + inv.Number
			r.B2B = append(r.B2B, inv)
		}
	}
	for _, p := range f.B2CL {
		for _, in := range p.Inv {
			for _, it := range in.Itms {
				rate, a, err := it.Det.parse()
				if err != nil {
					return Return{}, fmt.Errorf("gstr1: B2CL invoice %q: %w", in.Num, err)
				}
				r.addUnreg(UnregKey{POS: p.POS, RateBP: rate}, a)
			}
		}
	}
	for _, s := range f.B2CS {
		rate, a, err := s.parse()
		if err != nil {
			return Return{}, fmt.Errorf("gstr1: B2CS place of supply %q: %w", s.POS, err)
		}
		r.addUnreg(UnregKey{POS: s.POS, RateBP: rate}, a)
	}

	var other []string
	for k := range keys {
		if !slices.Contains(comparedKeys, k) && !slices.Contains(metaKeys, k) {
			other = append(other, k)
		}
	}
	slices.Sort(other)
	for _, k := range other {
		r.Notes = append(r.Notes, fmt.Sprintf("The filed return has a %q section, which this version does not compare.", k))
	}
	return r, nil
}

func (in filedInvoice) parse() (Invoice, error) {
	d, err := time.Parse("02-01-2006", in.Date)
	if err != nil {
		return Invoice{}, fmt.Errorf("gstr1: invoice %q has date %q, want DD-MM-YYYY", in.Num, in.Date)
	}
	val, err := amount(in.Val)
	if err != nil {
		return Invoice{}, fmt.Errorf("gstr1: invoice %q value: %w", in.Num, err)
	}
	inv := Invoice{Number: strings.TrimSpace(in.Num), Date: d, Value: val}
	for _, it := range in.Itms {
		_, a, err := it.Det.parse()
		if err != nil {
			return Invoice{}, fmt.Errorf("gstr1: invoice %q: %w", in.Num, err)
		}
		inv.add(a)
	}
	return inv, nil
}

func (f filedAmounts) parse() (rateBP int64, a Amounts, err error) {
	// A rate has at most two decimals, like an amount, so money.Parse gives basis points.
	rate, err := amount(f.Rt)
	if err != nil {
		return 0, Amounts{}, fmt.Errorf("rate: %w", err)
	}
	fields := []struct {
		n   json.Number
		dst *money.Paise
	}{{f.Txval, &a.Taxable}, {f.Iamt, &a.IGST}, {f.Camt, &a.CGST}, {f.Samt, &a.SGST}, {f.Csamt, &a.Cess}}
	for _, fl := range fields {
		if *fl.dst, err = amount(fl.n); err != nil {
			return 0, Amounts{}, err
		}
	}
	return int64(rate), a, nil
}

// amount converts a JSON number in rupees to paise. A missing number is zero.
func amount(n json.Number) (money.Paise, error) {
	if n == "" {
		return 0, nil
	}
	p, err := money.Parse(n.String())
	if err != nil {
		return 0, errors.New("amount " + n.String() + " is not rupees with at most two decimals")
	}
	return p, nil
}
