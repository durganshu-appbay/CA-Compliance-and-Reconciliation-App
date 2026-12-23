package gstr1

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestParseFiled(t *testing.T) {
	data, err := os.ReadFile("testdata/filed-202604.json")
	if err != nil {
		t.Fatal(err)
	}
	r, err := ParseFiled(data)
	if err != nil {
		t.Fatal(err)
	}
	if r.GSTIN != "27AAACS1234Q1Z5" || r.Period != "2026-04" {
		t.Errorf("GSTIN %q period %q", r.GSTIN, r.Period)
	}
	if len(r.B2B) != 2 {
		t.Fatalf("B2B = %+v", r.B2B)
	}
	inv := r.B2B[1]
	want := Invoice{
		CustomerGSTIN: "27AAFFP5678M1Z9", Number: "INV-2604-002", Date: time.Date(2026, 4, 10, 0, 0, 0, 0, time.UTC),
		Value: 5900000, Amounts: Amounts{Taxable: 5000000, CGST: 450000, SGST: 450000},
		Source: "Filed GSTR-1, B2B, invoice INV-2604-002",
	}
	if inv != want {
		t.Errorf("invoice = %+v\nwant %+v", inv, want)
	}
	if a := r.Unreg[UnregKey{POS: "27", RateBP: 500}]; a == nil || *a != (Amounts{Taxable: 1000000, CGST: 25000, SGST: 25000}) {
		t.Errorf("unregistered 27 @ 5%% = %+v", a)
	}
	if a := r.Unreg[UnregKey{POS: "24", RateBP: 1800}]; a == nil || *a != (Amounts{Taxable: 2000000, IGST: 360000}) {
		t.Errorf("unregistered 24 @ 18%% = %+v", a)
	}
	if len(r.Notes) != 1 || !strings.Contains(r.Notes[0], "hsn") {
		t.Errorf("notes = %q, want one about the hsn section", r.Notes)
	}
}

func TestParseFiledAddsB2CLToUnregistered(t *testing.T) {
	r, err := ParseFiled([]byte(`{"gstin":"27AAACS1234Q1Z5","fp":"052026",
		"b2cl":[{"pos":"24","inv":[{"inum":"L-1","idt":"02-05-2026","val":295000,
			"itms":[{"num":1,"itm_det":{"rt":18,"txval":250000,"iamt":45000}}]}]}],
		"b2cs":[{"sply_ty":"INTER","pos":"24","typ":"OE","rt":18,"txval":1000.5,"iamt":180.09}]}`))
	if err != nil {
		t.Fatal(err)
	}
	got := r.Unreg[UnregKey{POS: "24", RateBP: 1800}]
	if got == nil || *got != (Amounts{Taxable: 25100050, IGST: 4518009}) {
		t.Errorf("unregistered 24 @ 18%% = %+v, want B2CL and B2CS added", got)
	}
}

func TestParseFiledRejects(t *testing.T) {
	for name, in := range map[string]string{
		"not json":         `nope`,
		"bad period":       `{"gstin":"27AAACS1234Q1Z5","fp":"2026-04"}`,
		"missing gstin":    `{"fp":"042026"}`,
		"three decimals":   `{"gstin":"27AAACS1234Q1Z5","fp":"042026","b2cs":[{"pos":"27","rt":5,"txval":10.005}]}`,
		"bad invoice date": `{"gstin":"27AAACS1234Q1Z5","fp":"042026","b2b":[{"ctin":"29AABCK1234L1Z2","inv":[{"inum":"X","idt":"2026-04-03","val":1}]}]}`,
	} {
		if _, err := ParseFiled([]byte(in)); err == nil {
			t.Errorf("%s: want error", name)
		}
	}
}
