package gstr2b

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/money"
)

// testdata/gstr2b-202604.json is invented, in the layout of GSTN's sample GSTR-2B.
func load(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/gstr2b-202604.json")
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestParseReadsEveryDocument(t *testing.T) {
	r, err := Parse(load(t))
	if err != nil {
		t.Fatal(err)
	}
	if r.GSTIN != "27AAACS1234Q1Z5" || r.Period != "2026-04" || r.Generated.Format("2006-01-02") != "2026-05-14" {
		t.Errorf("header = %q %q %v", r.GSTIN, r.Period, r.Generated)
	}
	if len(r.Unread) != 0 {
		t.Errorf("unread = %v", r.Unread)
	}
	count := map[string]int{}
	for _, d := range r.Docs {
		count[d.Part+"."+d.Section]++
	}
	want := map[string]int{"docdata.b2b": 4, "docdata.cdnr": 1, "docdata.isd": 1, "docdata.impg": 1, "docRejdata.b2b": 1}
	for k, n := range want {
		if count[k] != n {
			t.Errorf("%s: %d documents, want %d", k, count[k], n)
		}
	}

	first := r.Docs[0]
	if first.SupplierGSTIN != "27AAECP2222B1Z3" || first.Number != "PP/26/101" || first.Date.Format("02-01-2006") != "03-04-2026" ||
		*first.Taxable != 2000000 || first.CGST != 180000 || first.SGST != 180000 || first.IGST != 0 || *first.Value != 2360000 ||
		first.SupplierPeriod != "2026-04" || first.ITCAvailable != "Y" || first.ReverseCharge != "N" {
		t.Errorf("first document = %+v", first)
	}
	for _, d := range r.Docs {
		switch d.Section {
		case "cdnr":
			if d.Number != "PP/CN/07" || d.Type != "C" || d.SupplyType != "R" || *d.Taxable != 250000 {
				t.Errorf("note = %+v", d)
			}
		case "impg":
			if d.Number != "7654321" || d.PortCode != "INNSA1" || *d.Taxable != 2000275 || d.IGST != 360050 || d.Value != nil {
				t.Errorf("bill of entry = %+v", d)
			}
		case "isd":
			if d.Type != "ISDI" || d.Number != "ISD/26/004" || d.ITCAvailable != "Y" || d.CGST != 15000 {
				t.Errorf("ISD document = %+v", d)
			}
		}
		if d.Number == "PP/26/118" && (d.ITCAvailable != "N" || d.ITCReason != "P") {
			t.Errorf("ITC not available: %+v", d)
		}
	}
}

func TestParseReadsTheSummary(t *testing.T) {
	r, err := Parse(load(t))
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, l := range r.Summary {
		if l.Part == "itcavl" && l.Group == "nonrevsup" && l.Section == "" {
			found = true
			if l.CGST != 270000 || l.IGST != 180000 {
				t.Errorf("itcavl nonrevsup = %+v", l)
			}
		}
		if l.Part == "itcavl" && l.Group == "nonrevsup" && l.Section == "cdnr" && l.CGST != -22500 {
			t.Errorf("credit notes reduce ITC: %+v", l)
		}
	}
	if !found {
		t.Error("no itcavl nonrevsup total")
	}
}

func TestParseRefuses(t *testing.T) {
	good := string(load(t))
	cases := []struct{ name, file, want string }{
		{"not JSON", "hello", "no \"data\""},
		{"another return", `{"gstin":"27AAACS1234Q1Z5","fp":"042026","b2b":[]}`, "no \"data\""},
		{"bad GSTIN", strings.Replace(good, `"gstin": "27AAACS1234Q1Z5"`, `"gstin": "27AAACS1234"`, 1), "not a GSTIN"},
		{"bad period", strings.Replace(good, `"rtnprd": "042026"`, `"rtnprd": "2026-04"`, 1), "not a month"},
		{"three decimals", strings.Replace(good, `"txval": 20000,`, `"txval": 20000.125,`, 1), "more than two decimal places"},
		{"exponent", strings.Replace(good, `"txval": 20000,`, `"txval": 2e4,`, 1), "not written in rupees"},
		{"bad date", strings.Replace(good, `"dt": "03-04-2026"`, `"dt": "2026-04-03"`, 1), "not DD-MM-YYYY"},
		{"bad supplier", strings.Replace(good, `"ctin": "24AAFCG3333C1Z9"`, `"ctin": "X"`, 1), "supplier GSTIN"},
		{"no number", strings.Replace(good, `"inum": "GIW-0042"`, `"inum": ""`, 1), "has no number"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := Parse([]byte(c.file))
			if !errors.Is(err, ErrNotGSTR2B) || !strings.Contains(err.Error(), c.want) {
				t.Errorf("err = %v, want one containing %q", err, c.want)
			}
		})
	}
}

func TestParseListsUnknownSections(t *testing.T) {
	file := strings.Replace(string(load(t)), `"docdata": {`, `"docdata": { "newsec": [],`, 1)
	r, err := Parse([]byte(file))
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Unread) != 1 || r.Unread[0] != "docdata.newsec" {
		t.Errorf("unread = %v", r.Unread)
	}
}

func TestPaiseNeverUsesFloatingPoint(t *testing.T) {
	// 0.1 + 0.2 style values must come out exact.
	for in, want := range map[string]money.Paise{"0.1": 10, "0.29": 29, "1234567.89": 123456789, "-225": -22500} {
		got, err := paise(jsonNumber(in))
		if err != nil || got != want {
			t.Errorf("paise(%s) = %d, %v; want %d", in, got, err, want)
		}
	}
}

func jsonNumber(s string) json.Number { return json.Number(s) }
