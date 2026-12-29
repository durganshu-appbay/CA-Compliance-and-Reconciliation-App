// Package gstr2b reads the GSTR-2B JSON downloaded from the GST portal (Returns Dashboard,
// GSTR-2B, Download, Generate JSON). The portal file has the same shape as the GSTN API reply:
//
//	{"chksum": ..., "data": {"gstin", "rtnprd" (MMYYYY), "version", "gendt" (DD-MM-YYYY),
//	  "itcsumm": {...}, "docdata": {"b2b": [...], ...}, "docRejdata": {...}}}
//
// The layout comes from the public test files of the open-source india-compliance app (GSTN's
// own sample data) and its "Upload GSTR-2B" code; no client file was used. Amounts are rupees
// written as JSON numbers; they are read as text and turned into paise, never through floating
// point. A section this reader does not know is listed in Return.Unread, not dropped silently.
package gstr2b

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/money"
)

// ErrNotGSTR2B is wrapped by every error about the file's content.
var ErrNotGSTR2B = errors.New("gstr2b: not a GSTR-2B file")

// Parts of the file a document can come from.
const (
	PartAvailable = "docdata"    // the documents of the month
	PartRejected  = "docRejdata" // documents rejected on the IMS dashboard
	PartReversal  = "itcrev"     // ITC reversal (inside docdata)
)

// Return is what was read from one GSTR-2B file.
type Return struct {
	GSTIN     string
	Period    string // "YYYY-MM"
	Version   string
	Generated time.Time
	Docs      []Doc
	Summary   []SummaryLine
	Unread    []string // sections present in the file that this reader does not read
}

// Doc is one supplier document: an invoice, a note, an ISD document or a bill of entry.
// Fields the section does not have are empty (or nil).
type Doc struct {
	Part           string // PartAvailable, PartRejected or PartReversal
	Section        string // b2b, b2ba, cdnr, cdnra, isd, isda, impg, impgsez, ecom, ecoma
	SupplierGSTIN  string
	SupplierName   string
	SupplierFiled  *time.Time // the supplier's GSTR-1/IFF/5 filing date
	SupplierPeriod string     // "YYYY-MM"
	Type           string     // invoice type (R, SEZWP...), note type (C/D) or ISD type (ISDI/ISDC)
	SupplyType     string     // notes only
	Number         string
	Date           *time.Time
	OriginalType   string
	OriginalNumber string
	OriginalDate   *time.Time
	PlaceOfSupply  string
	ReverseCharge  string // "Y", "N" or ""
	ITCAvailable   string // "Y", "N", "T" or ""; for ISD documents the "eligible" flag
	ITCReason      string
	PortCode       string
	Value          *money.Paise
	Taxable        *money.Paise
	IGST           money.Paise
	CGST           money.Paise
	SGST           money.Paise
	Cess           money.Paise
}

// SummaryLine is one line of the ITC summary (itcsumm): Part is itcavl, itcunavl, itcrev or
// itcRejected, Group is nonrevsup, isdsup, revsup, imports or othersup, and Section is a
// section within the group, or "" for the group's total.
type SummaryLine struct {
	Part, Group, Section   string
	IGST, CGST, SGST, Cess money.Paise
}

// Sections read, in the order they are stored.
var sections = []string{"b2b", "b2ba", "cdnr", "cdnra", "isd", "isda", "impg", "impgsez", "ecom", "ecoma"}

var (
	gstinRe = regexp.MustCompile(`^[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z][1-9A-Z]Z[0-9A-Z]$`)
	monthRe = regexp.MustCompile(`^(0[1-9]|1[0-2])([0-9]{4})$`)
)

type file struct {
	Data *struct {
		GSTIN      string                     `json:"gstin"`
		Rtnprd     string                     `json:"rtnprd"`
		Version    string                     `json:"version"`
		Gendt      string                     `json:"gendt"`
		ITCSumm    map[string]json.RawMessage `json:"itcsumm"`
		DocData    map[string]json.RawMessage `json:"docdata"`
		DocRejData map[string]json.RawMessage `json:"docRejdata"`
	} `json:"data"`
}

// Parse reads a GSTR-2B JSON file.
func Parse(data []byte) (Return, error) {
	var f file
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	if err := d.Decode(&f); err != nil || f.Data == nil {
		return Return{}, fmt.Errorf("%w: it has no \"data\" section", ErrNotGSTR2B)
	}
	r := Return{GSTIN: strings.ToUpper(strings.TrimSpace(f.Data.GSTIN)), Version: f.Data.Version}
	if !gstinRe.MatchString(r.GSTIN) {
		return Return{}, fmt.Errorf("%w: its GSTIN %q is not a GSTIN", ErrNotGSTR2B, r.GSTIN)
	}
	p, ok := period(f.Data.Rtnprd)
	if !ok {
		return Return{}, fmt.Errorf("%w: its return period %q is not a month (MMYYYY)", ErrNotGSTR2B, f.Data.Rtnprd)
	}
	r.Period = p
	if f.Data.DocData == nil {
		return Return{}, fmt.Errorf("%w: it has no \"docdata\" section", ErrNotGSTR2B)
	}
	gen, err := date(f.Data.Gendt)
	if err != nil || gen == nil {
		return Return{}, fmt.Errorf("%w: its generation date %q is not a date (DD-MM-YYYY)", ErrNotGSTR2B, f.Data.Gendt)
	}
	r.Generated = *gen

	if err := r.readDocs(PartAvailable, f.Data.DocData); err != nil {
		return Return{}, err
	}
	if raw, ok := f.Data.DocData["itcrev"]; ok {
		var groups []map[string]json.RawMessage
		if err := decode(raw, &groups); err != nil {
			return Return{}, fmt.Errorf("%w: itcrev: %v", ErrNotGSTR2B, err)
		}
		for _, g := range groups {
			if err := r.readDocs(PartReversal, g); err != nil {
				return Return{}, err
			}
		}
	}
	if f.Data.DocRejData != nil {
		if err := r.readDocs(PartRejected, f.Data.DocRejData); err != nil {
			return Return{}, err
		}
	}
	if err := r.readSummary(f.Data.ITCSumm); err != nil {
		return Return{}, err
	}
	sort.Strings(r.Unread)
	return r, nil
}

// readDocs reads the sections of one part. Unknown sections are noted in r.Unread.
func (r *Return) readDocs(part string, secs map[string]json.RawMessage) error {
	for name := range secs {
		if !known(name) && (part != PartAvailable || name != "itcrev") {
			r.Unread = append(r.Unread, part+"."+name)
		}
	}
	for _, sec := range sections {
		raw, ok := secs[sec]
		if !ok || string(raw) == "null" {
			continue
		}
		var err error
		switch sec {
		case "isd", "isda":
			err = r.readISD(part, sec, raw)
		case "impg":
			err = r.readBOE(part, sec, "", "", raw)
		case "impgsez":
			err = r.readSEZ(part, sec, raw)
		default:
			err = r.readSuppliers(part, sec, raw)
		}
		if err != nil {
			return fmt.Errorf("%w: %s.%s: %v", ErrNotGSTR2B, part, sec, err)
		}
	}
	return nil
}

func known(sec string) bool {
	for _, s := range sections {
		if s == sec {
			return true
		}
	}
	return false
}

// A document as the file writes it; one struct covers invoices, notes and ISD documents.
type rawDoc struct {
	Inum, Typ, Dt, Pos, Rev, Itcavl, Rsn, Suptyp string
	Ntnum                                        string `json:"ntnum"`
	Oinum, Oidt                                  string
	Onttyp, Ontnum, Ontdt                        string
	Doctyp, Docnum, Docdt, Itcelg                string
	Odoctyp, Odocnum, Odocdt                     string
	Val, Txval                                   *json.Number
	Igst, Cgst, Sgst, Cess                       *json.Number
}

type rawSupplier struct {
	Ctin, Trdnm, Supfildt, Supprd string
	Inv, Nt, Doclist              []rawDoc
}

func (r *Return) readSuppliers(part, sec string, raw json.RawMessage) error {
	var sups []rawSupplier
	if err := decode(raw, &sups); err != nil {
		return err
	}
	for _, s := range sups {
		base, err := supplier(part, sec, s)
		if err != nil {
			return err
		}
		docs := s.Inv
		if strings.HasPrefix(sec, "cdnr") {
			docs = s.Nt
		}
		for _, d := range docs {
			doc := base
			if strings.HasPrefix(sec, "cdnr") {
				doc.Number, doc.Type, doc.SupplyType = d.Ntnum, d.Typ, d.Suptyp
				doc.OriginalType, doc.OriginalNumber = d.Onttyp, d.Ontnum
				if doc.OriginalDate, err = date(d.Ontdt); err != nil {
					return err
				}
			} else {
				doc.Number, doc.Type = d.Inum, d.Typ
				doc.OriginalNumber = d.Oinum
				if doc.OriginalDate, err = date(d.Oidt); err != nil {
					return err
				}
			}
			if doc.Number == "" {
				return fmt.Errorf("a document of %s has no number", s.Ctin)
			}
			if doc.Date, err = date(d.Dt); err != nil {
				return err
			}
			doc.PlaceOfSupply, doc.ReverseCharge, doc.ITCAvailable, doc.ITCReason = d.Pos, d.Rev, d.Itcavl, d.Rsn
			if err := amounts(&doc, d); err != nil {
				return fmt.Errorf("document %s: %v", doc.Number, err)
			}
			r.Docs = append(r.Docs, doc)
		}
	}
	return nil
}

func (r *Return) readISD(part, sec string, raw json.RawMessage) error {
	var sups []rawSupplier
	if err := decode(raw, &sups); err != nil {
		return err
	}
	for _, s := range sups {
		base, err := supplier(part, sec, s)
		if err != nil {
			return err
		}
		for _, d := range s.Doclist {
			doc := base
			doc.Type, doc.Number, doc.ITCAvailable = d.Doctyp, d.Docnum, d.Itcelg
			doc.OriginalType, doc.OriginalNumber = d.Odoctyp, d.Odocnum
			if doc.Number == "" {
				return fmt.Errorf("an ISD document of %s has no number", s.Ctin)
			}
			if doc.Date, err = date(d.Docdt); err != nil {
				return err
			}
			if doc.OriginalDate, err = date(d.Odocdt); err != nil {
				return err
			}
			if err := amounts(&doc, d); err != nil {
				return fmt.Errorf("document %s: %v", doc.Number, err)
			}
			r.Docs = append(r.Docs, doc)
		}
	}
	return nil
}

type rawBOE struct {
	Refdt, Recdt, Portcode, Boenum, Boedt, Isamd string
	Txval, Igst, Cess                            *json.Number
}

func (r *Return) readBOE(part, sec, ctin, name string, raw json.RawMessage) error {
	var boes []rawBOE
	if err := decode(raw, &boes); err != nil {
		return err
	}
	for _, b := range boes {
		doc := Doc{Part: part, Section: sec, SupplierGSTIN: ctin, SupplierName: name, Number: b.Boenum, PortCode: b.Portcode}
		if doc.Number == "" {
			return errors.New("a bill of entry has no number")
		}
		var err error
		if doc.Date, err = date(b.Boedt); err != nil {
			return err
		}
		if doc.Taxable, err = optional(b.Txval); err != nil {
			return fmt.Errorf("bill of entry %s: %v", doc.Number, err)
		}
		for _, a := range []struct {
			n *json.Number
			p *money.Paise
		}{{b.Igst, &doc.IGST}, {b.Cess, &doc.Cess}} {
			if *a.p, err = required(a.n); err != nil {
				return fmt.Errorf("bill of entry %s: %v", doc.Number, err)
			}
		}
		r.Docs = append(r.Docs, doc)
	}
	return nil
}

func (r *Return) readSEZ(part, sec string, raw json.RawMessage) error {
	var sups []struct {
		Ctin, Trdnm string
		Boe         json.RawMessage
	}
	if err := decode(raw, &sups); err != nil {
		return err
	}
	for _, s := range sups {
		if err := r.readBOE(part, sec, strings.ToUpper(s.Ctin), s.Trdnm, s.Boe); err != nil {
			return err
		}
	}
	return nil
}

func supplier(part, sec string, s rawSupplier) (Doc, error) {
	d := Doc{Part: part, Section: sec, SupplierGSTIN: strings.ToUpper(strings.TrimSpace(s.Ctin)), SupplierName: s.Trdnm}
	if !gstinRe.MatchString(d.SupplierGSTIN) {
		return Doc{}, fmt.Errorf("supplier GSTIN %q is not a GSTIN", s.Ctin)
	}
	var err error
	if d.SupplierFiled, err = date(s.Supfildt); err != nil {
		return Doc{}, err
	}
	if s.Supprd != "" {
		p, ok := period(s.Supprd)
		if !ok {
			return Doc{}, fmt.Errorf("supplier period %q is not a month (MMYYYY)", s.Supprd)
		}
		d.SupplierPeriod = p
	}
	return d, nil
}

// amounts reads a document's value, taxable value and taxes. The value and the taxable value
// may be absent (ITC reversal rows have no taxable value); the taxes are 0 when absent.
func amounts(doc *Doc, d rawDoc) error {
	var err error
	if doc.Value, err = optional(d.Val); err != nil {
		return err
	}
	if doc.Taxable, err = optional(d.Txval); err != nil {
		return err
	}
	for _, a := range []struct {
		n *json.Number
		p *money.Paise
	}{{d.Igst, &doc.IGST}, {d.Cgst, &doc.CGST}, {d.Sgst, &doc.SGST}, {d.Cess, &doc.Cess}} {
		if a.n == nil {
			continue
		}
		if *a.p, err = paise(*a.n); err != nil {
			return err
		}
	}
	return nil
}

func (r *Return) readSummary(parts map[string]json.RawMessage) error {
	partNames := make([]string, 0, len(parts))
	for p := range parts {
		partNames = append(partNames, p)
	}
	sort.Strings(partNames)
	for _, part := range partNames {
		var groups map[string]map[string]json.RawMessage
		if err := decode(parts[part], &groups); err != nil {
			return fmt.Errorf("%w: itcsumm.%s: %v", ErrNotGSTR2B, part, err)
		}
		groupNames := make([]string, 0, len(groups))
		for g := range groups {
			groupNames = append(groupNames, g)
		}
		sort.Strings(groupNames)
		for _, group := range groupNames {
			fields := groups[group]
			total, err := taxes(fields)
			if err != nil {
				return fmt.Errorf("%w: itcsumm.%s.%s: %v", ErrNotGSTR2B, part, group, err)
			}
			total.Part, total.Group = part, group
			r.Summary = append(r.Summary, total)
			secNames := make([]string, 0, len(fields))
			for k := range fields {
				if !isTax(k) {
					secNames = append(secNames, k)
				}
			}
			sort.Strings(secNames)
			for _, sec := range secNames {
				var inner map[string]json.RawMessage
				if err := decode(fields[sec], &inner); err != nil {
					return fmt.Errorf("%w: itcsumm.%s.%s.%s: %v", ErrNotGSTR2B, part, group, sec, err)
				}
				line, err := taxes(inner)
				if err != nil {
					return fmt.Errorf("%w: itcsumm.%s.%s.%s: %v", ErrNotGSTR2B, part, group, sec, err)
				}
				line.Part, line.Group, line.Section = part, group, sec
				r.Summary = append(r.Summary, line)
			}
		}
	}
	return nil
}

func isTax(k string) bool { return k == "igst" || k == "cgst" || k == "sgst" || k == "cess" }

func taxes(fields map[string]json.RawMessage) (SummaryLine, error) {
	var l SummaryLine
	for k, p := range map[string]*money.Paise{"igst": &l.IGST, "cgst": &l.CGST, "sgst": &l.SGST, "cess": &l.Cess} {
		raw, ok := fields[k]
		if !ok {
			continue
		}
		var n json.Number
		if err := decode(raw, &n); err != nil {
			return SummaryLine{}, fmt.Errorf("%s is not a number", k)
		}
		v, err := paise(n)
		if err != nil {
			return SummaryLine{}, err
		}
		*p = v
	}
	return l, nil
}

func decode(raw json.RawMessage, v any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	return d.Decode(v)
}

func optional(n *json.Number) (*money.Paise, error) {
	if n == nil {
		return nil, nil
	}
	p, err := paise(*n)
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func required(n *json.Number) (money.Paise, error) {
	if n == nil {
		return 0, nil
	}
	return paise(*n)
}

// paise turns a JSON number such as 729248.16 into paise. Exponents and more than two decimal
// places are refused: the portal writes rupees with at most two.
func paise(n json.Number) (money.Paise, error) {
	s := n.String()
	if strings.ContainsAny(s, "eE") {
		return 0, fmt.Errorf("amount %s is not written in rupees and paise", s)
	}
	p, err := money.Parse(s)
	if err != nil {
		return 0, fmt.Errorf("amount %s has more than two decimal places or is not an amount", s)
	}
	return p, nil
}

// period turns "MMYYYY" into "YYYY-MM".
func period(s string) (string, bool) {
	m := monthRe.FindStringSubmatch(s)
	if m == nil {
		return "", false
	}
	return m[2] + "-" + m[1], true
}

// date reads "DD-MM-YYYY"; an empty string is no date.
func date(s string) (*time.Time, error) {
	if strings.TrimSpace(s) == "" {
		return nil, nil
	}
	t, err := time.Parse("02-01-2006", strings.TrimSpace(s))
	if err != nil {
		return nil, fmt.Errorf("date %q is not DD-MM-YYYY", s)
	}
	return &t, nil
}
