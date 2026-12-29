package form26as

import (
	"errors"
	"os"
	"strings"
	"testing"
)

// testdata holds invented statements in the TRACES text layout, with CRLF line endings.
func load(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestParseForm26AS(t *testing.T) {
	s, err := Parse([]byte(load(t, "form26as-2025-26.txt")))
	if err != nil {
		t.Fatal(err)
	}
	if s.Form != "26AS" || s.PAN != "AAACS1234Q" || s.Year != "2025-26" {
		t.Errorf("header = %q %q %q", s.Form, s.PAN, s.Year)
	}
	if len(s.Deductors) != 3 {
		t.Fatalf("%d deductors, want 3", len(s.Deductors))
	}
	alpha := s.Deductors[0]
	if alpha.Part != "I" || alpha.Name != "ALPHA TEST BUYERS LIMITED" || alpha.TAN != "PNEA12345B" ||
		alpha.Amount != 15000000 || alpha.Tax != 300000 || alpha.Deposited != 300000 || len(alpha.Entries) != 2 {
		t.Errorf("first deductor = %+v", alpha)
	}
	e := alpha.Entries[0]
	if e.Section != "194C" || e.TransactionDate.Format("2006-01-02") != "2025-06-15" || e.Status != "F" ||
		e.BookingDate.Format("2006-01-02") != "2025-08-20" || e.Remarks != "" || e.Amount != 10000000 || e.Deposited != 200000 {
		t.Errorf("first entry = %+v", e)
	}
	// A reversal in brackets is negative; an entry not booked yet has no booking date.
	rev := s.Deductors[1].Entries[1]
	if rev.Amount != -1500000 || rev.Tax != -150000 || rev.BookingDate != nil || rev.Status != "U" || rev.Remarks != "G" {
		t.Errorf("reversal = %+v", rev)
	}
	tcs := s.Deductors[2]
	if tcs.Part != "VI" || tcs.TAN != "NGPG67890D" || tcs.Entries[0].Section != "206CR" || tcs.Deposited != 52000 {
		t.Errorf("TCS = %+v", tcs)
	}
	// Part VII has a refund line; the empty parts are not reported.
	if len(s.Unread) != 1 || s.Unread["VII"] != 1 {
		t.Errorf("unread = %v", s.Unread)
	}
}

func TestParseForm168(t *testing.T) {
	s, err := Parse([]byte(load(t, "form168-2026-27.txt")))
	if err != nil {
		t.Fatal(err)
	}
	if s.Form != "168" || s.Year != "2026-27" || len(s.Deductors) != 3 {
		t.Fatalf("statement = %+v", s)
	}
	// Form 168 prints "Section Code", four-digit codes and (₹) in its column names.
	if e := s.Deductors[0].Entries[0]; e.Section != "1024" || e.Amount != 10000000 {
		t.Errorf("first entry = %+v", e)
	}
}

func TestParseReadsLFFiles(t *testing.T) {
	lf := strings.ReplaceAll(load(t, "form26as-2025-26.txt"), "\r\n", "\n")
	if _, err := Parse([]byte(lf)); err != nil {
		t.Fatal(err)
	}
}

func TestParseRefuses(t *testing.T) {
	good := load(t, "form26as-2025-26.txt")
	cases := []struct{ name, file, want string }{
		{"not a statement", "hello\r\nworld", "no header with the PAN"},
		{"bad PAN", strings.Replace(good, "^AAACS1234Q^", "^AAACS1234^", 1), "not a PAN"},
		{"bad year", strings.Replace(good, "^2025-26^2026-27^", "^2025-27^2026-27^", 1), "not a year"},
		{"no Part VI", strings.Replace(good, "^PART-VI - ", "^PART VIX - ", 1), "no Part VI"},
		{"totals differ", strings.Replace(good, "^150000.00^3000.00^3000.00", "^150000.00^3000.00^2900.00", 1), "differ from the sum"},
		{"blank amount", strings.Replace(good, "^100000.00^2000.00^2000.00", "^100000.00^^2000.00", 1), "blank"},
		{"three decimals", strings.Replace(good, "^50000.00^1000.00", "^50000.001^1000.00", 1), "not an amount"},
		{"bad TAN", strings.Replace(good, "^PNEA12345B^", "^PNEA1234^", 1), "not a TAN"},
		{"column missing", strings.Replace(good, "^Total TDS Deposited(Rs.)", "^Total Deposited(Rs.)", 1), "no \"Total TDS Deposited(Rs.)\" column"},
		{"unknown line", strings.Replace(good, "\r\n\r\n2^BETA", "\r\nGRAND TOTAL^^^235000.00\r\n2^BETA", 1), "not understood"},
		{"bad date", strings.Replace(good, "^15-Jun-2025^", "^2025-06-15^", 1), "not a date"},
		{"not UTF-8", "\xff\xfe" + good, "not UTF-8"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := Parse([]byte(c.file))
			if !errors.Is(err, ErrNotStatement) || !strings.Contains(err.Error(), c.want) {
				t.Errorf("err = %v, want one containing %q", err, c.want)
			}
		})
	}
}
