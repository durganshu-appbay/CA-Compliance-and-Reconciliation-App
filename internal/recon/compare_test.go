package recon

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/forms/gstr1"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/money"
)

func may(d int) time.Time { return time.Date(2026, 5, d, 0, 0, 0, 0, time.UTC) }
func apr(d int) time.Time { return time.Date(2026, 4, d, 0, 0, 0, 0, time.UTC) }

func parseFile(t *testing.T, path string) gstr1.Return {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	r, err := gstr1.ParseFiled(data)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// Clean data must produce zero differences (CLAUDE.md working practice).
func TestCleanMonthHasNoDifferences(t *testing.T) {
	books := gstr1.FromBooks([]gstr1.BookVoucher{
		{Number: "INV-2604-001", Date: apr(3), PartyGSTIN: "29AABCK1234L1Z2", POS: "29", Lines: []gstr1.BookLine{
			{Kind: "party", Amount: -11800000}, {Kind: "sales", Amount: 10000000}, {Kind: "igst", RateBP: 1800, Amount: 1800000}}},
		{Number: " inv-2604-002 ", Date: apr(10), PartyGSTIN: "27AAFFP5678M1Z9", POS: "27", Lines: []gstr1.BookLine{ // case and spaces are ignored
			{Kind: "party", Amount: -5900000}, {Kind: "sales", Amount: 5000000},
			{Kind: "cgst", RateBP: 900, Amount: 450000}, {Kind: "sgst", RateBP: 900, Amount: 450000}}},
		{Number: "INV-2604-003", Date: apr(15), POS: "27", Lines: []gstr1.BookLine{
			{Kind: "party", Amount: -1050000}, {Kind: "sales", Amount: 1000000},
			{Kind: "cgst", RateBP: 250, Amount: 25000}, {Kind: "sgst", RateBP: 250, Amount: 25000}}},
		{Number: "INV-2604-004", Date: apr(20), POS: "24", Lines: []gstr1.BookLine{
			{Kind: "party", Amount: -2360000}, {Kind: "sales", Amount: 2000000}, {Kind: "igst", RateBP: 1800, Amount: 360000}}},
	})
	// " inv-2604-002 " must still pair with the filed "INV-2604-002": case and spaces are ignored.
	for _, f := range Compare(books, parseFile(t, "../forms/gstr1/testdata/filed-202604.json")) {
		if f.Kind != KindNote {
			t.Errorf("unexpected finding on clean data: %s", f.Message)
		}
	}
}

// mayBooks has the planted differences against testdata/filed-202605.json:
//   - INV-2605-002: books ₹80,000 taxable, filed ₹75,000 (turnover differs)
//   - INV-2605-003: in the books, not filed
//   - INV-2605-009: filed, not in the books
var mayBooks = []gstr1.BookVoucher{
	{Number: "INV-2605-001", Date: may(4), PartyGSTIN: "29AABCK1234L1Z2", POS: "29", Lines: []gstr1.BookLine{
		{Kind: "party", Amount: -23600000}, {Kind: "sales", Amount: 20000000}, {Kind: "igst", RateBP: 1800, Amount: 3600000}}},
	{Number: "INV-2605-002", Date: may(12), PartyGSTIN: "27AAFFP5678M1Z9", POS: "27", Lines: []gstr1.BookLine{
		{Kind: "party", Amount: -9440000}, {Kind: "sales", Amount: 8000000},
		{Kind: "cgst", RateBP: 900, Amount: 720000}, {Kind: "sgst", RateBP: 900, Amount: 720000}}},
	{Number: "INV-2605-003", Date: may(20), PartyGSTIN: "29AABCK1234L1Z2", POS: "29", Lines: []gstr1.BookLine{
		{Kind: "party", Amount: -3540000}, {Kind: "sales", Amount: 3000000}, {Kind: "igst", RateBP: 1800, Amount: 540000}}},
	{Number: "INV-2605-004", Date: may(25), POS: "27", Lines: []gstr1.BookLine{
		{Kind: "party", Amount: -1260000}, {Kind: "sales", Amount: 1200000},
		{Kind: "cgst", RateBP: 250, Amount: 30000}, {Kind: "sgst", RateBP: 250, Amount: 30000}}},
}

func TestPlantedDifferencesAreFound(t *testing.T) {
	got := Compare(gstr1.FromBooks(mayBooks), parseFile(t, "testdata/filed-202605.json"))

	type want struct {
		kind, field, key string
		books, filed     *money.Paise
	}
	p := func(n int64) *money.Paise { v := money.Paise(n); return &v }
	wants := []want{
		{KindB2BDiffers, "taxable", "27AAFFP5678M1Z9|INV-2605-002", p(8000000), p(7500000)},
		{KindB2BDiffers, "cgst", "27AAFFP5678M1Z9|INV-2605-002", p(720000), p(675000)},
		{KindB2BDiffers, "sgst", "27AAFFP5678M1Z9|INV-2605-002", p(720000), p(675000)},
		{KindB2BDiffers, "value", "27AAFFP5678M1Z9|INV-2605-002", p(9440000), p(8850000)},
		{KindB2BNotFiled, "value", "29AABCK1234L1Z2|INV-2605-003", p(3540000), nil},
		{KindB2BNotInBooks, "value", "29AABCK1234L1Z2|INV-2605-009", nil, p(1180000)},
		{KindTotalDiffers, "taxable", "month", p(32200000), p(29700000)},
		{KindTotalDiffers, "igst", "month", p(4140000), p(3780000)},
		{KindTotalDiffers, "cgst", "month", p(750000), p(705000)},
		{KindTotalDiffers, "sgst", "month", p(750000), p(705000)},
	}
	var diffs []Finding
	for _, f := range got {
		if f.Kind != KindNote {
			diffs = append(diffs, f)
		}
	}
	if len(diffs) != len(wants) {
		for _, f := range diffs {
			t.Logf("got: %s %s %s", f.Kind, f.Field, f.Key)
		}
		t.Fatalf("got %d differences, want %d", len(diffs), len(wants))
	}
	for i, w := range wants {
		f := diffs[i]
		if f.Kind != w.kind || f.Field != w.field || f.Key != w.key || !eq(f.Books, w.books) || !eq(f.Filed, w.filed) {
			t.Errorf("finding %d = %s %s %s books=%v filed=%v\nwant %+v", i, f.Kind, f.Field, f.Key, f.Books, f.Filed, w)
		}
		if strings.Contains(strings.ToLower(f.Message), "wrong") {
			t.Errorf("finding %d says wrong: %s", i, f.Message)
		}
	}
	if m := diffs[0].Message; !strings.Contains(m, "differs by ₹5,000.00") || !strings.Contains(m, "₹80,000.00") ||
		!strings.Contains(m, "₹75,000.00") || !strings.Contains(m, "Tally voucher INV-2605-002") {
		t.Errorf("message = %q, want both values, the difference and the source", m)
	}
}

func TestUnregisteredDifference(t *testing.T) {
	books := gstr1.FromBooks([]gstr1.BookVoucher{{Number: "C-1", Date: may(2), POS: "27", Lines: []gstr1.BookLine{
		{Kind: "sales", Amount: 1000000}, {Kind: "cgst", RateBP: 250, Amount: 25000}, {Kind: "sgst", RateBP: 250, Amount: 25000}}}})
	filed, err := gstr1.ParseFiled([]byte(`{"gstin":"27AAACS1234Q1Z5","fp":"052026",
		"b2cs":[{"pos":"27","rt":5,"txval":9000,"camt":225,"samt":225},{"pos":"24","rt":18,"txval":100,"iamt":18}]}`))
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, f := range Compare(books, filed) {
		if f.Kind == KindUnregDiffers || f.Kind == KindUnregNotInBooks {
			keys = append(keys, f.Kind+" "+f.Field+" "+f.Key)
		}
	}
	want := "unreg_not_in_books taxable 24|1800,unreg_differs taxable 27|500,unreg_differs cgst 27|500,unreg_differs sgst 27|500"
	if strings.Join(keys, ",") != want {
		t.Errorf("got  %s\nwant %s", strings.Join(keys, ","), want)
	}
}

func TestNotesAreKept(t *testing.T) {
	books := gstr1.FromBooks([]gstr1.BookVoucher{{Number: "NOPOS-1", Date: may(2), Lines: []gstr1.BookLine{
		{Kind: "sales", Amount: 100}, {Kind: "igst", RateBP: 1800, Amount: 18}}}})
	filed := parseFile(t, "testdata/filed-202605.json")
	var notes int
	for _, f := range Compare(books, filed) {
		if f.Kind == KindNote {
			notes++
		}
	}
	if notes != 2 { // the voucher without place of supply, and the filed hsn section
		t.Errorf("notes = %d, want 2", notes)
	}
}

func eq(a, b *money.Paise) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}
