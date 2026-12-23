package tally

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/money"
)

// fakeTally replays the saved replies in testdata, choosing by the request's collection ID
// and, for vouchers, its from-date. It fails the test on any other request.
func fakeTally(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		req := string(body)
		var file string
		switch {
		case strings.Contains(req, "<ID>CALedgers</ID>"):
			file = "testdata/ledgers.xml"
		case strings.Contains(req, "<ID>CASalesVouchers</ID>") && strings.Contains(req, "<SVFROMDATE>20260401</SVFROMDATE>"):
			file = "testdata/vouchers-202604.xml"
		case strings.Contains(req, "<ID>CASalesVouchers</ID>") && strings.Contains(req, "<SVFROMDATE>20260501</SVFROMDATE>"):
			file = "testdata/vouchers-202605.xml"
		default:
			t.Errorf("unexpected Tally request: %s", req)
			http.Error(w, "unexpected", http.StatusBadRequest)
			return
		}
		b, err := os.ReadFile(file)
		if err != nil {
			t.Error(err)
		}
		_, _ = w.Write(b)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func date(s string) time.Time {
	d, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return d
}

func TestLedgers(t *testing.T) {
	c := NewClient(fakeTally(t).URL)
	ls, err := c.Ledgers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]Ledger{}
	for _, l := range ls {
		byName[l.Name] = l
	}
	if len(byName) != 11 {
		t.Errorf("got %d ledgers, want 11", len(byName))
	}
	cases := map[string]Ledger{
		"Sales @ 5%":       {Name: "Sales @ 5%", PrimaryGroup: "Sales Accounts"},
		"Output CGST 2.5%": {Name: "Output CGST 2.5%", PrimaryGroup: "Duties & Taxes", DutyHead: "CGST", RateBP: 250},
		"Output IGST 18%":  {Name: "Output IGST 18%", PrimaryGroup: "Duties & Taxes", DutyHead: "IGST", RateBP: 1800},
		"Kaveri Test Distributors": {Name: "Kaveri Test Distributors", PrimaryGroup: "Sundry Debtors",
			PartyGSTIN: "29AABCK1234L1Z2", StateName: "Karnataka"},
	}
	for name, want := range cases {
		if got := byName[name]; got != want {
			t.Errorf("%s = %+v, want %+v", name, got, want)
		}
	}
}

func TestSalesVouchers(t *testing.T) {
	c := NewClient(fakeTally(t).URL)
	vs, err := c.SalesVouchers(context.Background(), date("2026-04-01"), date("2026-04-30"))
	if err != nil {
		t.Fatal(err)
	}
	if len(vs) != 5 {
		t.Fatalf("got %d vouchers, want 5", len(vs))
	}
	v := vs[1]
	if v.GUID != "test-guid-2604-002" || v.Number != "INV-2604-002" || !v.Date.Equal(date("2026-04-10")) ||
		v.PartyName != "Pune Test Retail LLP" || v.PartyGSTIN != "27AAFFP5678M1Z9" || v.PlaceOfSupply != "Maharashtra" || v.Cancelled {
		t.Errorf("voucher 2 = %+v", v)
	}
	wantLines := []Line{
		{Ledger: "Pune Test Retail LLP", Amount: money.Paise(-5900000)},
		{Ledger: "Sales @ 18%", Amount: money.Paise(5000000)},
		{Ledger: "Output CGST 9%", Amount: money.Paise(450000)},
		{Ledger: "Output SGST 9%", Amount: money.Paise(450000)},
	}
	if len(v.Lines) != len(wantLines) {
		t.Fatalf("voucher 2 lines = %+v", v.Lines)
	}
	for i := range wantLines {
		if v.Lines[i] != wantLines[i] {
			t.Errorf("line %d = %+v, want %+v", i, v.Lines[i], wantLines[i])
		}
	}
	if !vs[4].Cancelled {
		t.Error("INV-2604-005 should be cancelled")
	}
}

func TestTallyErrorIsReported(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`<ENVELOPE><HEADER><VERSION>1</VERSION><STATUS>0</STATUS></HEADER>` +
			`<BODY><DATA><LINEERROR>Could not find Company</LINEERROR></DATA></BODY></ENVELOPE>`))
	}))
	defer srv.Close()
	_, err := NewClient(srv.URL).Ledgers(context.Background())
	if err == nil || !strings.Contains(err.Error(), "Could not find Company") {
		t.Errorf("err = %v, want Tally's message", err)
	}
}

func TestTallyNotRunning(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close() // nothing listens on url now
	_, err := NewClient(url).Ledgers(context.Background())
	if err == nil || !strings.Contains(err.Error(), "is TallyPrime open") {
		t.Errorf("err = %v, want a hint to open TallyPrime", err)
	}
}
