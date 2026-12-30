package tds

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/books"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/money"
)

func day(s string) time.Time {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return t
}

// Invented books: a contract charge of Rs 50,000 with Rs 1,000 TDS (2%), paid on 2 May.
var vouchers = []books.Voucher{
	{ID: 1, BaseType: "Journal", Type: "Journal", Number: "1", Date: day("2026-04-02"), Party: "Kiran Contractors", Lines: []books.Line{
		{Ledger: "Contract Charges", Category: "indirect_expense", Amount: -5000000},
		{Ledger: "Kiran Contractors", Category: "creditor", Amount: 4900000, IsParty: true},
		{Ledger: "TDS Payable 194C", GUID: "g-194c", Category: "tds", Amount: 100000},
	}},
	{ID: 2, BaseType: "Payment", Type: "Payment", Number: "4", Date: day("2026-05-02"), Party: "Test Bank", Lines: []books.Line{
		{Ledger: "TDS Payable 194C", GUID: "g-194c", Category: "tds", Amount: -100000},
		{Ledger: "Test Bank", Category: "bank", Amount: 100000, IsParty: true},
	}},
}

func statement(t *testing.T) Statement {
	t.Helper()
	ds, ps := Read(vouchers, map[string]string{"Kiran Contractors": "ABCPK1234L"})
	alloc, unpaid := Allocate(ds, ps)
	if len(alloc) != 1 || len(unpaid) != 0 {
		t.Fatalf("alloc %+v unpaid %+v", alloc, unpaid)
	}
	return Statement{TaxYear: 2026, Quarter: "Q1", Created: day("2026-07-10"),
		Deductor: Deductor{Name: "SHREE TEST TRADERS PVT LTD", PAN: "AAACS1234Q", TAN: "MUMS12345B", Type: "K",
			Address: [5]string{"12 TEST ROAD", "", "", "", "PUNE"}, State: "19", Pincode: "411001", Email: "accounts@example.com",
			Phone: "2012345678", RespName: "RAVI TEST", RespDesignation: "DIRECTOR", RespPAN: "ABCPS5678K", RespAddress: "12 TEST ROAD",
			RespState: "19", RespPincode: "411001", RespEmail: "ravi@example.com", RespPhone: "9876543210"},
		Challans: []Challan{{Payment: ps[0], BSR: "0510002", Serial: "12345"}},
		Lines:    alloc,
		Section:  func(string) string { return "1024" },
	}
}

func TestReadAndAllocate(t *testing.T) {
	ds, ps := Read(vouchers, map[string]string{"Kiran Contractors": "ABCPK1234L"})
	if len(ds) != 1 || ds[0].Amount != 5000000 || ds[0].Tax != 100000 || ds[0].PAN != "ABCPK1234L" || len(ps) != 1 {
		t.Fatalf("deductions %+v payments %+v", ds, ps)
	}
	// A payment of half pays half; the rest is unpaid.
	half := ps[0]
	half.Amount = 50000
	alloc, unpaid := Allocate(ds, []Payment{half})
	if len(alloc) != 1 || alloc[0].Tax != 50000 || len(unpaid) != 1 || unpaid[0].Tax != 50000 {
		t.Errorf("alloc %+v unpaid %+v", alloc, unpaid)
	}
	// A payment before the deduction does not pay it.
	early := ps[0]
	early.Date = day("2026-03-31")
	if alloc, unpaid := Allocate(ds, []Payment{early}); len(alloc) != 0 || len(unpaid) != 1 {
		t.Errorf("early payment: alloc %+v unpaid %+v", alloc, unpaid)
	}
}

func TestForm140Layout(t *testing.T) {
	s := statement(t)
	if p := s.Problems(); len(p) != 0 {
		t.Fatalf("problems: %v", p)
	}
	text := s.Text()
	lines := strings.Split(strings.TrimSuffix(text, "\r\n"), "\r\n")
	want := map[string]int{"FH": 18, "BH": 72, "CD": 30, "DD": 45}
	if len(lines) != 4 {
		t.Fatalf("lines = %q", lines)
	}
	for _, l := range lines {
		f := strings.Split(l, "^")
		if n := want[f[1]]; len(f) != n {
			t.Errorf("%s has %d fields, want %d: %s", f[1], len(f), n, l)
		}
	}
	if !strings.Contains(lines[3], "^ABCPK1234L^Kiran Contractors^") || !strings.Contains(lines[3], "^1024^") ||
		!strings.Contains(lines[3], "^50000.00^") || !strings.Contains(lines[3], "^2.0000^") {
		t.Errorf("DD = %s", lines[3])
	}
	if !strings.Contains(lines[2], "^1000.00^0.00^0.00^0.00^1000.00^C^^0510002^^12345^^02052026^") {
		t.Errorf("CD = %s", lines[2])
	}
}

func TestForm140WaitsForMissingDetails(t *testing.T) {
	s := statement(t)
	s.Deductor.TAN = ""
	s.Challans[0].BSR = ""
	s.Section = func(string) string { return "" }
	p := strings.Join(s.Problems(), "; ")
	for _, want := range []string{"TAN", "BSR code", "section code"} {
		if !strings.Contains(p, want) {
			t.Errorf("problems %q do not name %s", p, want)
		}
	}
}

func TestRateCheck(t *testing.T) {
	ds, _ := Read(vouchers, map[string]string{"Kiran Contractors": "ABCPK1234L"})
	rates := func(sec, kind string, _ time.Time) (int64, bool) {
		if sec == "1024" {
			return 200, true
		}
		return 0, false
	}
	if got := CheckRates(ds, func(string) string { return "1024" }, rates, flat(2000)); len(got) != 0 {
		t.Errorf("2%% of 50,000 is 1,000: %+v", got)
	}
	// At 1% (section 1023) 1,000 differs from 500.
	rates1 := func(string, string, time.Time) (int64, bool) { return 100, true }
	got := CheckRates(ds, func(string) string { return "1023" }, rates1, flat(2000))
	if len(got) != 1 || got[0].Expected != 50000 || !got[0].Checked {
		t.Errorf("1%%: %+v", got)
	}
	// No PAN: the 20% rate applies.
	noPAN, _ := Read(vouchers, nil)
	got = CheckRates(noPAN, func(string) string { return "1024" }, rates, flat(2000))
	if len(got) != 1 || got[0].Expected != money.Paise(1000000) {
		t.Errorf("no PAN: %+v", got)
	}
	// Purchase of goods (1031) without a PAN: 5%, not 20% (Income-tax Act 2025 s.397(2)(b)(i)).
	bySection := func(sec string, _ time.Time) (int64, bool) {
		if sec == "1031" {
			return 500, true
		}
		return 2000, true
	}
	goods := func(string, string, time.Time) (int64, bool) { return 10, true }
	got = CheckRates(noPAN, func(string) string { return "1031" }, goods, bySection)
	if len(got) != 1 || got[0].Expected != money.Paise(250000) {
		t.Errorf("no PAN, purchase of goods: %+v, want 5%% of 50,000 = 2,500", got)
	}
	// No no-PAN rate entered: not checked, never guessed.
	none := func(string, time.Time) (int64, bool) { return 0, false }
	got = CheckRates(noPAN, func(string) string { return "1024" }, rates, none)
	if len(got) != 1 || got[0].Checked {
		t.Errorf("no no-PAN rate: %+v, want a note", got)
	}
}

// The file passes the government's FVU, when FVU is set up on this computer (CA_FVU_DIR; Java
// on PATH; a desktop session). CI has no FVU, so there it is skipped.
//
// FVU checks a challan that paid tax against the challan file (.csi) the e-filing portal gives for
// the TAN, which cannot be invented; CA_FVU_CSI names one when there is. Without it, the layout is
// checked on the same statement with a nil challan and a transporter's deduction (remark T, no
// tax), which FVU validates without a challan file.
func TestForm140PassesFVU(t *testing.T) {
	dir := os.Getenv("CA_FVU_DIR")
	if dir == "" {
		t.Skip("CA_FVU_DIR is not set")
	}
	// FVU checks the structure of TANs and PANs, so this test uses the identifiers of Protean's
	// own published sample Form 140 file (140RQ1.txt), which are test values.
	s := statement(t)
	s.Deductor.TAN, s.Deductor.PAN, s.Deductor.RespPAN = "BLRF02329F", "BRNPA6677G", "BRNPA8898H"
	s.Lines[0].Deduction.PAN = "BRNPA6778G"
	text, csi := s.Text(), os.Getenv("CA_FVU_CSI")
	if csi == "" {
		text = nilChallan(t, text)
	}
	res, err := RunFVU(context.Background(), dir, text, csi)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Errors) > 0 {
		t.Fatalf("FVU errors:\n%s\nfile:\n%s", strings.Join(res.Errors, "\n"), text)
	}
	if csi != "" && (!res.Valid || len(res.Upload) == 0) {
		t.Errorf("with a challan file FVU should make the upload file: %+v", res)
	}
}

// nilChallan turns the statement's challan into a nil challan and its deduction into a
// transporter's, on which no tax is deducted (remark T).
func nilChallan(t *testing.T, text string) string {
	t.Helper()
	lines := strings.Split(strings.TrimSuffix(text, "\r\n"), "\r\n")
	for i, l := range lines {
		f := strings.Split(l, "^")
		switch f[1] {
		case "BH":
			f[46] = "0.00"
		case "CD":
			f[5] = "Y"
			for _, k := range []int{7, 8, 9, 10, 11, 20, 21, 23, 24} {
				f[k] = "0.00"
			}
			f[12], f[14], f[16], f[18], f[22] = "", "", "", "30062026", ""
		case "DD":
			f[23], f[24], f[26], f[27], f[31] = "0.00", "0.00", "", "0.0000", "T"
		}
		lines[i] = strings.Join(f, "^")
	}
	return strings.Join(lines, "\r\n") + "\r\n"
}

// FVU does find errors: an unknown section code is one.
func TestFVUFindsAWrongSection(t *testing.T) {
	dir := os.Getenv("CA_FVU_DIR")
	if dir == "" {
		t.Skip("CA_FVU_DIR is not set")
	}
	s := statement(t)
	s.Deductor.TAN, s.Deductor.PAN, s.Deductor.RespPAN = "BLRF02329F", "BRNPA6677G", "BRNPA8898H"
	s.Lines[0].Deduction.PAN = "BRNPA6778G"
	s.Section = func(string) string { return "9999" }
	res, err := RunFVU(context.Background(), dir, nilChallan(t, s.Text()), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Errors) == 0 || res.Valid {
		t.Errorf("FVU should reject section 9999: %+v", res)
	}
}

// flat is a no-PAN rate that is the same for every section and date.
func flat(bp int64) func(string, time.Time) (int64, bool) {
	return func(string, time.Time) (int64, bool) { return bp, true }
}
