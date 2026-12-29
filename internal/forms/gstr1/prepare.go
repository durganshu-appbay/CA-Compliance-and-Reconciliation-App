package gstr1

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/books"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/forms"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/money"
)

// Portal JSON of a GSTR-1, in the GST portal's offline-tool layout (field names as in GSTN's
// API and the open-source india-compliance app). Only the sections prepared here are written.
type portalJSON struct {
	GSTIN string       `json:"gstin"`
	FP    string       `json:"fp"`
	B2B   []portalB2B  `json:"b2b,omitempty"`
	B2CL  []portalB2CL `json:"b2cl,omitempty"`
	B2CS  []portalB2CS `json:"b2cs,omitempty"`
	CDNR  []portalCDNR `json:"cdnr,omitempty"`
}

type portalB2B struct {
	CTIN string          `json:"ctin"`
	Inv  []portalInvoice `json:"inv"`
}

type portalInvoice struct {
	Inum   string       `json:"inum"`
	Idt    string       `json:"idt"`
	Val    forms.Amount `json:"val"`
	POS    string       `json:"pos,omitempty"`
	Rchrg  string       `json:"rchrg,omitempty"`
	InvTyp string       `json:"inv_typ,omitempty"`
	Itms   []portalItem `json:"itms"`
}

type portalItem struct {
	Num int       `json:"num"`
	Det portalDet `json:"itm_det"`
}

type portalDet struct {
	Rt    forms.Rate    `json:"rt"`
	Txval forms.Amount  `json:"txval"`
	Iamt  forms.Amount  `json:"iamt"`
	Camt  *forms.Amount `json:"camt,omitempty"`
	Samt  *forms.Amount `json:"samt,omitempty"`
	Csamt forms.Amount  `json:"csamt"`
}

type portalB2CL struct {
	POS string          `json:"pos"`
	Inv []portalInvoice `json:"inv"`
}

type portalB2CS struct {
	SplyTy string       `json:"sply_ty"`
	POS    string       `json:"pos"`
	Typ    string       `json:"typ"`
	Rt     forms.Rate   `json:"rt"`
	Txval  forms.Amount `json:"txval"`
	Iamt   forms.Amount `json:"iamt"`
	Camt   forms.Amount `json:"camt"`
	Samt   forms.Amount `json:"samt"`
	Csamt  forms.Amount `json:"csamt"`
}

type portalCDNR struct {
	CTIN string       `json:"ctin"`
	Nt   []portalNote `json:"nt"`
}

type portalNote struct {
	Ntty   string       `json:"ntty"`
	NtNum  string       `json:"nt_num"`
	NtDt   string       `json:"nt_dt"`
	Val    forms.Amount `json:"val"`
	POS    string       `json:"pos"`
	Rchrg  string       `json:"rchrg"`
	InvTyp string       `json:"inv_typ"`
	Itms   []portalItem `json:"itms"`
}

// doc is an outward document as GSTR-1 needs it.
type doc struct {
	v       books.Voucher
	note    string // "", "C" (credit note) or "D" (debit note)
	value   money.Paise
	rate    int64
	amounts Amounts
}

// Prepare builds a GSTIN's GSTR-1 for a "YYYY-MM" month from the books (plan 2.3).
// [ASSUMPTION] needs CA check:
//   - outward documents are Sales vouchers, and Credit and Debit Notes that have a sales line;
//   - a party with a GSTIN makes a B2B invoice (or CDNR note); otherwise an inter-State
//     invoice above the B2CL limit on its date is B2CL, and the rest is B2CS by place of supply
//     and rate;
//   - the rate is the sales lines' single rate; reverse charge is taken as "N" and the invoice
//     type as "R" (Tally's flags for them are not synced yet);
//   - a document with no single rate or no place of supply, a sale to an SEZ party, and a note to
//     an unregistered party are not prepared: they are listed and left blank.
//
// HSN summary and documents issued are never prepared here; they are blank fields.
func Prepare(gstin, period string, vs []books.Voucher, b2clMin func(time.Time) (money.Paise, bool)) forms.Form {
	home := gstin[:2]
	out := portalJSON{GSTIN: gstin, FP: period[5:7] + period[:4]}
	var f forms.Form
	sections := map[string]*section{}
	order := []string{"b2b", "b2cl", "b2cs", "cdnr.credit", "cdnr.debit"}
	for _, k := range order {
		sections[k] = &section{}
	}
	var skipped []forms.Source
	skip := func(d doc, why string) {
		f.Notes = append(f.Notes, fmt.Sprintf("%s was not prepared: %s. Check it by hand.", ref(d.v), why))
		skipped = append(skipped, forms.Source{Ref: ref(d.v), VoucherID: d.v.ID, Paise: int64(d.amounts.Taxable)})
	}

	b2b := map[string]*portalB2B{}
	b2cl := map[string]*portalB2CL{}
	b2cs := map[[3]string]*portalB2CS{}
	cdnr := map[string]*portalCDNR{}
	for _, v := range vs {
		d, ok := outward(v)
		if !ok {
			continue
		}
		switch {
		case d.rate == 0:
			skip(d, "it has no single GST rate")
			continue
		case v.POS == "":
			skip(d, "it has no place of supply")
			continue
		case containsSEZ(v.PartyRegType):
			skip(d, "the party is an SEZ unit, whose invoice type is not synced")
			continue
		case d.note != "" && v.PartyGSTIN == "":
			skip(d, "a note to an unregistered party (CDNUR or a B2CS adjustment) is not prepared yet")
			continue
		}
		item := portalItem{Num: 1, Det: det(d, v.POS != home)}
		src := forms.Source{Ref: ref(v), VoucherID: v.ID, Paise: int64(d.amounts.Taxable)}
		switch {
		case d.note != "":
			key := "cdnr.credit"
			if d.note == "D" {
				key = "cdnr.debit"
			}
			sections[key].add(d.amounts, src)
			c := cdnr[v.PartyGSTIN]
			if c == nil {
				c = &portalCDNR{CTIN: v.PartyGSTIN}
				cdnr[v.PartyGSTIN] = c
			}
			c.Nt = append(c.Nt, portalNote{Ntty: d.note, NtNum: v.Number, NtDt: v.Date.Format("02-01-2006"),
				Val: forms.Amount(d.value), POS: v.POS, Rchrg: "N", InvTyp: "R", Itms: []portalItem{item}})
		case v.PartyGSTIN != "":
			sections["b2b"].add(d.amounts, src)
			b := b2b[v.PartyGSTIN]
			if b == nil {
				b = &portalB2B{CTIN: v.PartyGSTIN}
				b2b[v.PartyGSTIN] = b
			}
			b.Inv = append(b.Inv, portalInvoice{Inum: v.Number, Idt: v.Date.Format("02-01-2006"), Val: forms.Amount(d.value),
				POS: v.POS, Rchrg: "N", InvTyp: "R", Itms: []portalItem{item}})
		default:
			limit, known := b2clMin(v.Date)
			inter := v.POS != home
			if inter && !known {
				skip(d, "the B2CL limit for its date is not entered")
				continue
			}
			if inter && d.value > limit {
				sections["b2cl"].add(d.amounts, src)
				c := b2cl[v.POS]
				if c == nil {
					c = &portalB2CL{POS: v.POS}
					b2cl[v.POS] = c
				}
				c.Inv = append(c.Inv, portalInvoice{Inum: v.Number, Idt: v.Date.Format("02-01-2006"), Val: forms.Amount(d.value),
					Itms: []portalItem{item}})
				continue
			}
			sections["b2cs"].add(d.amounts, src)
			ty := "INTRA"
			if inter {
				ty = "INTER"
			}
			k := [3]string{ty, v.POS, fmt.Sprint(d.rate)}
			s := b2cs[k]
			if s == nil {
				s = &portalB2CS{SplyTy: ty, POS: v.POS, Typ: "OE", Rt: forms.Rate(d.rate)}
				b2cs[k] = s
			}
			s.Txval += forms.Amount(d.amounts.Taxable)
			s.Iamt += forms.Amount(d.amounts.IGST)
			s.Camt += forms.Amount(d.amounts.CGST)
			s.Samt += forms.Amount(d.amounts.SGST)
			s.Csamt += forms.Amount(d.amounts.Cess)
		}
	}
	for _, k := range sortedKeys(b2b) {
		out.B2B = append(out.B2B, *b2b[k])
	}
	for _, k := range sortedKeys(b2cl) {
		out.B2CL = append(out.B2CL, *b2cl[k])
	}
	var csKeys [][3]string
	for k := range b2cs {
		csKeys = append(csKeys, k)
	}
	sort.Slice(csKeys, func(i, j int) bool { return fmt.Sprint(csKeys[i]) < fmt.Sprint(csKeys[j]) })
	for _, k := range csKeys {
		out.B2CS = append(out.B2CS, *b2cs[k])
	}
	for _, k := range sortedKeys(cdnr) {
		out.CDNR = append(out.CDNR, *cdnr[k])
	}
	f.Output = out

	titles := map[string]string{
		"b2b": "4A B2B invoices", "b2cl": "5 B2C (large) invoices", "b2cs": "7 B2C (others)",
		"cdnr.credit": "9B Credit notes (registered)", "cdnr.debit": "9B Debit notes (registered)",
	}
	for _, k := range order {
		s := sections[k]
		for _, c := range []struct {
			col, label string
			p          money.Paise
		}{{"taxable", "Taxable value", s.a.Taxable}, {"igst", "Integrated tax", s.a.IGST}, {"cgst", "Central tax", s.a.CGST},
			{"sgst", "State/UT tax", s.a.SGST}, {"cess", "Cess", s.a.Cess}} {
			f.Fields = append(f.Fields, forms.Field{Key: k + "|" + c.col, Section: titles[k], Label: c.label, Paise: forms.P(c.p),
				Formula: "Sum of " + count(len(s.src), "document") + " from the books", Sources: s.src})
		}
	}
	f.Fields = append(f.Fields,
		forms.Field{Key: "hsn|taxable", Section: "12 HSN summary", Label: "Taxable value by HSN",
			Formula: "HSN codes are not synced from Tally yet: prepare Table 12 on the portal"},
		forms.Field{Key: "doc_issue|count", Section: "13 Documents issued", Label: "Documents issued",
			Formula: "Not prepared yet: enter Table 13 on the portal"})
	if len(skipped) > 0 {
		var sum money.Paise
		for _, s := range skipped {
			sum += money.Paise(s.Paise)
		}
		f.Fields = append(f.Fields, forms.Field{Key: "skipped|taxable", Section: "Not prepared",
			Label:   fmt.Sprintf("Taxable value of %d documents not prepared (%s)", len(skipped), sum),
			Formula: "Each is listed in the notes; report them on the portal by hand", Sources: skipped})
	}
	return f
}

type section struct {
	a   Amounts
	src []forms.Source
}

func (s *section) add(a Amounts, src forms.Source) {
	s.a.add(a)
	s.src = append(s.src, src)
}

// outward reads an outward document from a voucher. Amounts come out positive for a sale or a
// debit note and for a credit note alike (a credit note's lines are debits in Tally).
func outward(v books.Voucher) (doc, bool) {
	d := doc{v: v}
	switch {
	case v.BaseType == "Sales":
	case v.BaseType == "Credit Note" && v.Has("sales"):
		d.note = "C"
	case v.BaseType == "Debit Note" && v.Has("sales"):
		d.note = "D"
	default:
		return doc{}, false
	}
	sign := money.Paise(1)
	if d.note == "C" {
		sign = -1
	}
	d.amounts = Amounts{Taxable: sign * v.Sum("sales"), IGST: sign * v.Sum("gst_igst"), CGST: sign * v.Sum("gst_cgst"),
		SGST: sign * v.Sum("gst_sgst"), Cess: sign * v.Sum("gst_cess")}
	d.value = -sign * v.PartyAmount() // the customer's debit is negative
	var rates []int64
	for _, l := range v.Lines {
		if l.Category == "sales" && l.RateBP != 0 {
			rates = addRate(rates, l.RateBP)
		}
	}
	if len(rates) == 1 {
		d.rate = rates[0]
	}
	return d, true
}

func det(d doc, inter bool) portalDet {
	out := portalDet{Rt: forms.Rate(d.rate), Txval: forms.Amount(d.amounts.Taxable), Iamt: forms.Amount(d.amounts.IGST),
		Csamt: forms.Amount(d.amounts.Cess)}
	if !inter {
		c, s := forms.Amount(d.amounts.CGST), forms.Amount(d.amounts.SGST)
		out.Camt, out.Samt = &c, &s
	}
	return out
}

func ref(v books.Voucher) string {
	return fmt.Sprintf("Tally %s %s, %s", v.Type, v.Number, v.Date.Format("02-01-2006"))
}

func containsSEZ(regType string) bool { return strings.Contains(regType, "SEZ") }

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// count writes a number with its noun: "1 document", "3 documents".
func count(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}
