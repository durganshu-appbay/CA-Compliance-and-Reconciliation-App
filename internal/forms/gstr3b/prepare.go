// Package gstr3b prepares a GSTIN's GSTR-3B (and the PMT-06 payment of a QRMP month) from the
// books and the uploaded GSTR-2B (plan 2.3).
//
// Field keys are "table|row|column", with "|place" added in Table 3.2, the same keys the reader
// of the filed GSTR-3B PDF (internal/portal/gstr3b) uses, so a prepared and a filed return can be
// compared cell by cell. [ASSUMPTION] Every mapping below needs CA check:
//   - 3.1(a): sales, plus debit notes and less credit notes that have a sales line, on vouchers
//     that carry GST; a voucher with no GST, or a sale to an SEZ party, cannot be placed (zero
//     rated, nil, exempt or non-GST), so 3.1(b), (c) and (e) are 0 only when there is none;
//   - 3.2: the inter-State part of 3.1(a) to unregistered, composition and UIN-holder parties;
//   - 4(A)(1), (3), (4), (5) and 4(D)(2) come from GSTR-2B's ITC summary (imports, reverse-charge
//     supplies, ISD, other supplies; ITC not available), as the portal fills them;
//   - 3.1(d), 3.1.1, 4(A)(2), 4(B), 4(D)(1), 5 and 5.1 are not in the synced books: left blank;
//   - 4(C) = 4(A) - 4(B); 6.1 tax payable = 3.1(a) + 3.1(b) + 3.1.1(i), and 3.1(d) for reverse
//     charge.
package gstr3b

import (
	"fmt"
	"sort"
	"strings"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/books"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/forms"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/money"
)

// TwoB is the ITC summary of the month's GSTR-2B: part (itcavl, itcunavl, ...) and group
// (nonrevsup, isdsup, revsup, imports, othersup) totals. nil when no GSTR-2B was uploaded.
type TwoB map[[2]string]Taxes

// Taxes are the four taxes of a GSTR-2B summary line.
type Taxes struct{ IGST, CGST, SGST, Cess money.Paise }

var (
	tax4      = []string{"igst", "cgst", "sgst", "cess"}
	all5      = []string{"taxable", "igst", "cgst", "sgst", "cess"}
	colLabels = map[string]string{"taxable": "Taxable value", "igst": "Integrated tax", "cgst": "Central tax",
		"sgst": "State/UT tax", "cess": "Cess", "inter": "Inter-State", "intra": "Intra-State", "payable": "Tax payable"}
	titles = map[string]string{
		"3.1": "3.1 Outward supplies and inward supplies liable to reverse charge", "3.1.1": "3.1.1 Supplies through e-commerce operators u/s 9(5)",
		"3.2": "3.2 Inter-State supplies to unregistered, composition and UIN holders", "4": "4 Eligible ITC",
		"5": "5 Exempt, nil-rated and non-GST inward supplies", "5.1": "5.1 Interest and late fee", "6.1": "6.1 Payment of tax",
		"pmt06": "PMT-06 Tax to deposit",
	}
)

// Prepare builds the GSTR-3B fields. twoB is nil when no GSTR-2B was uploaded for the month.
func Prepare(gstin string, vs []books.Voucher, twoB TwoB) forms.Form {
	home := gstin[:2]
	var f forms.Form
	add := func(table, row, col, label string, p *money.Paise, formula string, src []forms.Source) {
		f.Fields = append(f.Fields, forms.Field{Key: table + "|" + row + "|" + col, Section: titles[table],
			Label: label + ": " + colLabels[col], Paise: p, Formula: formula, Sources: src})
	}
	blank := func(table, row, label, why string, cols []string) {
		for _, c := range cols {
			add(table, row, c, label, nil, why, nil)
		}
	}

	// Outward supplies.
	var a [5]money.Paise
	var aSrc, unplaced []forms.Source
	type placeKey struct{ row, pos string }
	places := map[placeKey]*[2]money.Paise{}
	placeSrc := map[placeKey][]forms.Source{}
	for _, v := range vs {
		sign, ok := outwardSign(v)
		if !ok {
			continue
		}
		t := [5]money.Paise{sign * v.Sum("sales"), sign * v.Sum("gst_igst"), sign * v.Sum("gst_cgst"), sign * v.Sum("gst_sgst"), sign * v.Sum("gst_cess")}
		src := forms.Source{Ref: ref(v), VoucherID: v.ID, Paise: int64(t[0])}
		if t[1]+t[2]+t[3]+t[4] == 0 || strings.Contains(v.PartyRegType, "SEZ") {
			unplaced = append(unplaced, src)
			continue
		}
		for i := range a {
			a[i] += t[i]
		}
		aSrc = append(aSrc, src)
		if v.POS != "" && v.POS != home {
			row := ""
			switch {
			case v.PartyGSTIN == "":
				row = "unregistered"
			case strings.Contains(v.PartyRegType, "Composition"):
				row = "composition"
			case strings.Contains(v.PartyRegType, "UIN"):
				row = "uin"
			}
			if row != "" {
				k := placeKey{row, v.POS}
				if places[k] == nil {
					places[k] = &[2]money.Paise{}
				}
				places[k][0] += t[0]
				places[k][1] += t[1]
				placeSrc[k] = append(placeSrc[k], src)
			}
		}
	}
	for i, c := range all5 {
		add("3.1", "a", c, "(a) Outward taxable supplies", forms.P(a[i]),
			"Sales, debit notes less credit notes with GST: "+count(len(aSrc), "voucher"), aSrc)
	}
	if len(unplaced) == 0 {
		why := "0: every outward voucher carries GST and none is to an SEZ party"
		for _, c := range []string{"taxable", "igst", "cess"} {
			add("3.1", "b", c, "(b) Zero rated", forms.P(0), why, nil)
		}
		add("3.1", "c", "taxable", "(c) Nil rated and exempted", forms.P(0), why, nil)
		add("3.1", "e", "taxable", "(e) Non-GST outward", forms.P(0), why, nil)
	} else {
		why := count(len(unplaced), "outward voucher") + " with no GST or to an SEZ party: place them by hand"
		for _, c := range []string{"taxable", "igst", "cess"} {
			add("3.1", "b", c, "(b) Zero rated", nil, why, unplaced)
		}
		add("3.1", "c", "taxable", "(c) Nil rated and exempted", nil, why, unplaced)
		add("3.1", "e", "taxable", "(e) Non-GST outward", nil, why, unplaced)
	}
	blank("3.1", "d", "(d) Inward supplies liable to reverse charge", "Reverse-charge purchases are not marked in the synced books: enter by hand", all5)
	blank("3.1.1", "i", "(i) Supplies on which the e-commerce operator pays tax", "Not in the synced books: enter by hand", all5)
	blank("3.1.1", "ii", "(ii) Supplies through an e-commerce operator", "Not in the synced books: enter by hand", []string{"taxable"})

	var keys []placeKey
	for k := range places {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].row != keys[j].row {
			return keys[i].row > keys[j].row // unregistered, uin, composition
		}
		return keys[i].pos < keys[j].pos
	})
	rowLabels := map[string]string{"unregistered": "Unregistered persons", "composition": "Composition taxable persons", "uin": "UIN holders"}
	for _, k := range keys {
		for i, c := range []string{"taxable", "igst"} {
			f.Fields = append(f.Fields, forms.Field{Key: "3.2|" + k.row + "|" + c + "|" + k.pos, Section: titles["3.2"],
				Label: rowLabels[k.row] + ", place of supply " + k.pos + ": " + colLabels[c], Paise: forms.P(places[k][i]),
				Formula: "Inter-State part of 3.1(a)", Sources: placeSrc[k]})
		}
	}

	// ITC.
	fromTwoB := func(row, label, part, group string) {
		if twoB == nil {
			blank("4", row, label, "Upload the month's GSTR-2B on the Documents tab, then prepare again", tax4)
			return
		}
		t := twoB.sum(part, group)
		src := []forms.Source{{Ref: fmt.Sprintf("GSTR-2B ITC summary: %s %s", part, group)}}
		for i, p := range []money.Paise{t.IGST, t.CGST, t.SGST, t.Cess} {
			add("4", row, tax4[i], label, forms.P(p), "From the GSTR-2B ITC summary ("+part+" "+group+")", src)
		}
	}
	fromTwoB("A1", "(A)(1) Import of goods", "itcavl", "imports")
	blank("4", "A2", "(A)(2) Import of services", "Not in GSTR-2B or the synced books: enter by hand", tax4)
	fromTwoB("A3", "(A)(3) Inward supplies liable to reverse charge", "itcavl", "revsup")
	fromTwoB("A4", "(A)(4) Inward supplies from ISD", "itcavl", "isdsup")
	fromTwoB("A5", "(A)(5) All other ITC", "itcavl", "nonrevsup")
	blank("4", "B1", "(B)(1) Reversed as per rules 38, 42, 43 and section 17(5)", "A decision for the CA: enter by hand", tax4)
	blank("4", "B2", "(B)(2) Reversed, others", "A decision for the CA: enter by hand", tax4)
	for _, c := range tax4 {
		var in []string
		for _, r := range []string{"A1", "A2", "A3", "A4", "A5"} {
			in = append(in, "4|"+r+"|"+c)
		}
		in = append(in, "-4|B1|"+c, "-4|B2|"+c)
		f.Fields = append(f.Fields, forms.Field{Key: "4|C|" + c, Section: titles["4"], Label: "(C) Net ITC available: " + colLabels[c],
			Formula: "4(A) less 4(B)", Inputs: in})
	}
	blank("4", "D1", "(D)(1) ITC reclaimed, reversed in an earlier period", "A decision for the CA: enter by hand", tax4)
	fromTwoB("D2", "(D)(2) Ineligible under section 16(4) and place of supply", "itcunavl", "*")

	blank("5", "composition_exempt_nil", "From composition, exempt and nil-rated suppliers", "Not in the synced books: enter by hand", []string{"inter", "intra"})
	blank("5", "non_gst", "Non-GST supply", "Not in the synced books: enter by hand", []string{"inter", "intra"})
	blank("5.1", "interest", "Interest", "Enter by hand (the liability ledger, 4e, works it out)", tax4)
	blank("5.1", "late_fee", "Late fee", "Enter by hand", []string{"cgst", "sgst"})

	for _, c := range tax4 {
		in := []string{"3.1|a|" + c, "3.1.1|i|" + c}
		if c == "igst" || c == "cess" {
			in = append(in, "3.1|b|"+c)
		}
		f.Fields = append(f.Fields, forms.Field{Key: "6.1|" + c + "|payable", Section: titles["6.1"],
			Label: "Other than reverse charge, " + colLabels[c] + ": tax payable", Formula: "3.1(a) + 3.1(b) + 3.1.1(i)", Inputs: in})
	}
	for _, c := range tax4 {
		f.Fields = append(f.Fields, forms.Field{Key: "6.1|rc_" + c + "|payable", Section: titles["6.1"],
			Label: "Reverse charge, " + colLabels[c] + ": tax payable", Formula: "3.1(d)", Inputs: []string{"3.1|d|" + c}})
	}
	if len(unplaced) > 0 {
		f.Notes = append(f.Notes, count(len(unplaced), "outward voucher")+" with no GST or to an SEZ party, so 3.1(b), (c) and (e) are left blank.")
	}
	if twoB == nil {
		f.Notes = append(f.Notes, "No GSTR-2B is uploaded for this month, so the ITC in Table 4 is blank.")
	}
	forms.Derive(f.Fields)
	return f
}

// PreparePMT06 builds a QRMP month's PMT-06: the GSTR-3B fields of the month and, per tax, the
// tax payable less the ITC of the same tax. [ASSUMPTION] needs CA check: credit of one tax used
// for another (cross-utilisation) is not applied; a negative figure means more ITC than tax.
func PreparePMT06(gstin string, vs []books.Voucher, twoB TwoB) forms.Form {
	f := Prepare(gstin, vs, twoB)
	for _, c := range tax4 {
		f.Fields = append(f.Fields, forms.Field{Key: "pmt06|" + c + "|due", Section: titles["pmt06"],
			Label: colLabels[c] + ": tax to deposit", Formula: "6.1 tax payable (both rows) less 4(C) of the same tax",
			Inputs: []string{"6.1|" + c + "|payable", "6.1|rc_" + c + "|payable", "-4|C|" + c}})
	}
	forms.Derive(f.Fields)
	return f
}

// sum adds the summary lines of a part and group ("*" = every group); only group totals count.
func (t TwoB) sum(part, group string) Taxes {
	var s Taxes
	for k, v := range t {
		if k[0] == part && (group == "*" || k[1] == group) {
			s.IGST += v.IGST
			s.CGST += v.CGST
			s.SGST += v.SGST
			s.Cess += v.Cess
		}
	}
	return s
}

// outwardSign says whether a voucher is an outward document, and the sign that makes its sales
// positive (-1 for a credit note).
func outwardSign(v books.Voucher) (money.Paise, bool) {
	switch {
	case v.BaseType == "Sales", v.BaseType == "Debit Note" && v.Has("sales"):
		return 1, true
	case v.BaseType == "Credit Note" && v.Has("sales"):
		return -1, true
	}
	return 0, false
}

func ref(v books.Voucher) string {
	return fmt.Sprintf("Tally %s %s, %s", v.Type, v.Number, v.Date.Format("02-01-2006"))
}

// Portal JSON of a GSTR-3B (the offline-tool layout; field names as in GSTN's API and the
// open-source india-compliance app's template).
type portalJSON struct {
	GSTIN     string    `json:"gstin"`
	RetPeriod string    `json:"ret_period"`
	Sup       supDetail `json:"sup_details"`
	InterSup  interSup  `json:"inter_sup"`
	ITC       itcElg    `json:"itc_elg"`
	Inward    inwardSup `json:"inward_sup"`
	Interest  intrLtfee `json:"intr_ltfee"`
	ECO       ecoDtls   `json:"eco_dtls"`
}

type amt5 struct {
	Txval forms.Amount `json:"txval"`
	Iamt  forms.Amount `json:"iamt"`
	Camt  forms.Amount `json:"camt"`
	Samt  forms.Amount `json:"samt"`
	Csamt forms.Amount `json:"csamt"`
}
type amtZero struct {
	Txval forms.Amount `json:"txval"`
	Iamt  forms.Amount `json:"iamt"`
	Csamt forms.Amount `json:"csamt"`
}
type amtTx struct {
	Txval forms.Amount `json:"txval"`
}
type supDetail struct {
	Osup    amt5    `json:"osup_det"`
	Zero    amtZero `json:"osup_zero"`
	NilExmp amtTx   `json:"osup_nil_exmp"`
	IsupRev amt5    `json:"isup_rev"`
	NonGST  amtTx   `json:"osup_nongst"`
}
type placeAmt struct {
	POS   string       `json:"pos"`
	Txval forms.Amount `json:"txval"`
	Iamt  forms.Amount `json:"iamt"`
}
type interSup struct {
	Unreg []placeAmt `json:"unreg_details"`
	Comp  []placeAmt `json:"comp_details"`
	UIN   []placeAmt `json:"uin_details"`
}
type tax4JSON struct {
	Ty    string       `json:"ty,omitempty"`
	Iamt  forms.Amount `json:"iamt"`
	Camt  forms.Amount `json:"camt"`
	Samt  forms.Amount `json:"samt"`
	Csamt forms.Amount `json:"csamt"`
}
type itcElg struct {
	Avl   []tax4JSON `json:"itc_avl"`
	Rev   []tax4JSON `json:"itc_rev"`
	Net   tax4JSON   `json:"itc_net"`
	Inelg []tax4JSON `json:"itc_inelg"`
}
type interIntra struct {
	Ty    string       `json:"ty"`
	Inter forms.Amount `json:"inter"`
	Intra forms.Amount `json:"intra"`
}
type inwardSup struct {
	Isup []interIntra `json:"isup_details"`
}
type intrLtfee struct {
	Intr  tax4JSON `json:"intr_details"`
	Ltfee tax4JSON `json:"ltfee_details"`
}
type ecoDtls struct {
	EcoSup    amt5  `json:"eco_sup"`
	EcoRegSup amtTx `json:"eco_reg_sup"`
}

// Blanks lists the keys of fields that have no value.
func Blanks(fields []forms.Field) []string {
	var out []string
	for _, f := range fields {
		if f.Paise == nil {
			out = append(out, f.Key)
		}
	}
	return out
}

// PortalJSON builds the GSTR-3B upload file from complete fields. It refuses while any field is
// blank: nothing is written as 0 that nobody entered.
func PortalJSON(gstin, period string, fields []forms.Field) (any, error) {
	if b := Blanks(fields); len(b) > 0 {
		return nil, fmt.Errorf("gstr3b: %d fields are blank", len(b))
	}
	v := map[string]money.Paise{}
	var places []forms.Field
	for _, f := range fields {
		v[f.Key] = *f.Paise
		if strings.HasPrefix(f.Key, "3.2|") {
			places = append(places, f)
		}
	}
	a := func(k string) forms.Amount { return forms.Amount(v[k]) }
	five := func(t, r string) amt5 {
		return amt5{a(t + "|" + r + "|taxable"), a(t + "|" + r + "|igst"), a(t + "|" + r + "|cgst"), a(t + "|" + r + "|sgst"), a(t + "|" + r + "|cess")}
	}
	four := func(ty, r string) tax4JSON {
		return tax4JSON{Ty: ty, Iamt: a(r + "|igst"), Camt: a(r + "|cgst"), Samt: a(r + "|sgst"), Csamt: a(r + "|cess")}
	}
	out := portalJSON{GSTIN: gstin, RetPeriod: period[5:7] + period[:4]}
	out.Sup = supDetail{Osup: five("3.1", "a"), Zero: amtZero{a("3.1|b|taxable"), a("3.1|b|igst"), a("3.1|b|cess")},
		NilExmp: amtTx{a("3.1|c|taxable")}, IsupRev: five("3.1", "d"), NonGST: amtTx{a("3.1|e|taxable")}}
	out.InterSup = interSup{Unreg: []placeAmt{}, Comp: []placeAmt{}, UIN: []placeAmt{}}
	for _, p := range places {
		parts := strings.Split(p.Key, "|") // 3.2, row, col, pos
		if parts[2] != "taxable" {
			continue
		}
		pa := placeAmt{POS: parts[3], Txval: forms.Amount(*p.Paise), Iamt: a("3.2|" + parts[1] + "|igst|" + parts[3])}
		switch parts[1] {
		case "unregistered":
			out.InterSup.Unreg = append(out.InterSup.Unreg, pa)
		case "composition":
			out.InterSup.Comp = append(out.InterSup.Comp, pa)
		case "uin":
			out.InterSup.UIN = append(out.InterSup.UIN, pa)
		}
	}
	out.ITC = itcElg{
		Avl:   []tax4JSON{four("IMPG", "4|A1"), four("IMPS", "4|A2"), four("ISRC", "4|A3"), four("ISD", "4|A4"), four("OTH", "4|A5")},
		Rev:   []tax4JSON{four("RUL", "4|B1"), four("OTH", "4|B2")},
		Net:   four("", "4|C"),
		Inelg: []tax4JSON{four("RUL", "4|D1"), four("OTH", "4|D2")},
	}
	out.Inward = inwardSup{Isup: []interIntra{
		{"GST", a("5|composition_exempt_nil|inter"), a("5|composition_exempt_nil|intra")},
		{"NONGST", a("5|non_gst|inter"), a("5|non_gst|intra")},
	}}
	out.Interest = intrLtfee{Intr: four("", "5.1|interest"), Ltfee: tax4JSON{Camt: a("5.1|late_fee|cgst"), Samt: a("5.1|late_fee|sgst")}}
	out.ECO = ecoDtls{EcoSup: five("3.1.1", "i"), EcoRegSup: amtTx{a("3.1.1|ii|taxable")}}
	return out, nil
}

// count writes a number with its noun: "1 voucher", "3 vouchers".
func count(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}
