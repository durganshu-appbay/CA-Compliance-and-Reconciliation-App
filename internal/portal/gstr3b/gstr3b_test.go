package gstr3b

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/money"
)

// The PDFs in testdata are made by web/scripts/make-gstr3b-pdfs.mjs from invented figures, laid
// out like the notified form.
func read(t *testing.T, name string) Return {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	r, err := ReadPDF(context.Background(), data)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func cell(r Return, table, row, col string) (*money.Paise, bool) {
	for _, v := range r.Values {
		if v.Table == table && v.Row == row && v.Column == col && v.Place == "" {
			return v.Paise, true
		}
	}
	return nil, false
}

func TestReadPDF(t *testing.T) {
	r := read(t, "gstr3b-202604.pdf")
	if r.GSTIN != "27AAACS1234Q1Z5" || r.Period != "2026-04" {
		t.Errorf("header = %q %q", r.GSTIN, r.Period)
	}
	if len(r.NotFound) != 0 || r.Blanks() != 0 {
		t.Errorf("not found %v, %d blanks", r.NotFound, r.Blanks())
	}
	want := []struct {
		table, row, col string
		paise           money.Paise
	}{
		{"3.1", "a", "taxable", 31000000}, {"3.1", "a", "igst", 900000}, {"3.1", "a", "cgst", 2340000}, {"3.1", "a", "cess", 0},
		{"3.1", "b", "taxable", 4000000}, {"3.1", "b", "cess", 0},
		{"3.1", "c", "taxable", 500000}, {"3.1", "d", "sgst", 90000}, {"3.1", "e", "taxable", 200000},
		{"3.1.1", "i", "cess", 0}, {"3.1.1", "ii", "taxable", 0},
		{"4", "A1", "igst", 360050}, {"4", "A3", "cgst", 90000}, {"4", "A4", "sgst", 15000}, {"4", "A5", "igst", 180000},
		{"4", "B1", "igst", 0}, {"4", "C", "igst", 540050}, {"4", "C", "cgst", 375000}, {"4", "D2", "cgst", 9000},
		{"5", "composition_exempt_nil", "intra", 150000}, {"5", "non_gst", "inter", 0}, {"5", "non_gst", "intra", 300000},
		{"5.1", "interest", "igst", 0}, {"5.1", "late_fee", "sgst", 0},
		{"6.1", "igst", "payable", 900000}, {"6.1", "igst", "itc_igst", 540050}, {"6.1", "igst", "cash", 359950},
		{"6.1", "cgst", "itc_cgst", 375000}, {"6.1", "cgst", "cash", 1965000}, {"6.1", "sgst", "itc_sgst", 375000},
		{"6.1", "cess", "late_fee", 0}, {"6.1", "rc_cgst", "payable", 90000}, {"6.1", "rc_sgst", "cash", 90000},
	}
	for _, w := range want {
		p, ok := cell(r, w.table, w.row, w.col)
		if !ok || p == nil || *p != w.paise {
			t.Errorf("Table %s row %s %s = %v (found %v), want %d", w.table, w.row, w.col, p, ok, w.paise)
		}
	}
	// Cells that do not apply are not read: 3.1(b) has no central tax, 5.1's late fee no IGST.
	for _, c := range [][3]string{{"3.1", "b", "cgst"}, {"5.1", "late_fee", "igst"}, {"6.1", "rc_igst", "itc_igst"}} {
		if _, ok := cell(r, c[0], c[1], c[2]); ok {
			t.Errorf("%v was read, but it does not apply", c)
		}
	}
	// Table 3.2 has one entry per place of supply.
	places := map[string]money.Paise{}
	for _, v := range r.Values {
		if v.Table == "3.2" && v.Column == "taxable" {
			places[v.Row+" "+v.Place] = *v.Paise
		}
	}
	if len(places) != 2 || places["unregistered 29-Karnataka"] != 3000000 || places["unregistered 24-Gujarat"] != 2000000 {
		t.Errorf("3.2 = %v", places)
	}
	for _, v := range r.Values {
		if v.Table == "4" && v.Row == "D1" && v.Label != "(1) ITC reclaimed which was reversed under Table" {
			t.Errorf("label = %q", v.Label)
		}
	}
}

// The 2017 layout: Table 3.1.1 is missing and one cell of Table 4 is empty. Both stay blank
// and are reported, never guessed.
func TestReadPDFLeavesWhatIsMissingBlank(t *testing.T) {
	r := read(t, "gstr3b-202604-old-layout.pdf")
	if len(r.NotFound) != 1 || r.NotFound[0] != "3.1.1" {
		t.Errorf("not found = %v", r.NotFound)
	}
	if p, ok := cell(r, "3.1.1", "i", "taxable"); !ok || p != nil {
		t.Errorf("3.1.1 (i) taxable = %v %v, want a blank", p, ok)
	}
	if p, ok := cell(r, "4", "A4", "cgst"); !ok || p != nil {
		t.Errorf("4 A4 central tax = %v, want a blank", p)
	}
	if p, _ := cell(r, "4", "A4", "sgst"); p == nil || *p != 15000 {
		t.Errorf("4 A4 state tax = %v, want 150.00", p)
	}
	if r.Blanks() != 6+1 { // 3.1.1: five cells of (i), one of (ii); and 4 A4 central tax
		t.Errorf("%d blanks, want 7", r.Blanks())
	}
	// The old wording of Table 4 is read into the same rows.
	if p, _ := cell(r, "4", "D2", "cgst"); p == nil || *p != 9000 {
		t.Errorf("4 D2 central tax = %v", p)
	}
}

func TestReadPDFRefusesOtherFiles(t *testing.T) {
	for name, data := range map[string][]byte{
		"another PDF": mustRead(t, "testdata/not-gstr3b.pdf"),
		"not a PDF":   []byte("%PDF-1.4 this is not really a PDF"),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ReadPDF(context.Background(), data); !errors.Is(err, ErrNotGSTR3B) {
				t.Errorf("err = %v, want ErrNotGSTR3B", err)
			}
		})
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestBlankHasEveryCellLabelled(t *testing.T) {
	cells := Blank()
	if len(cells) < 60 {
		t.Fatalf("%d cells", len(cells))
	}
	for _, c := range cells {
		if c.Label == "" || c.Paise != nil {
			t.Errorf("cell %s %s %s: label %q, paise %v", c.Table, c.Row, c.Column, c.Label, c.Paise)
		}
	}
}
