package money

import (
	"math"
	"testing"
)

func TestParse(t *testing.T) {
	cases := []struct {
		in   string
		want Paise
	}{
		{"0", 0},
		{"12", 1200},
		{"12.5", 1250},
		{"12.05", 1205},
		{"0.05", 5},
		{"-0.05", -5},
		{"1,23,456.78", 12345678},
		{"1234567.89", 123456789},
		{" 100.00 ", 10000},
		{"-1,00,000", -10000000},
		{"92233720368547758.07", math.MaxInt64},
	}
	for _, c := range cases {
		got, err := Parse(c.in)
		if err != nil {
			t.Errorf("Parse(%q) error: %v", c.in, err)
			continue
		}
		if got != c.want {
			t.Errorf("Parse(%q) = %d, want %d", c.in, got, c.want)
		}
	}
}

func TestParseRejects(t *testing.T) {
	for _, in := range []string{
		"", " ", "-", ".", "1.234", "1e3", "abc", "12.3.4", "₹100", "1,,000", "--1", "+-1",
		"92233720368547758.08", // one paisa over int64
	} {
		if got, err := Parse(in); err == nil {
			t.Errorf("Parse(%q) = %d, want error", in, got)
		}
	}
}

func TestString(t *testing.T) {
	cases := []struct {
		in   Paise
		want string
	}{
		{0, "0.00"},
		{5, "0.05"},
		{-5, "-0.05"},
		{1200, "12.00"},
		{100000, "1,000.00"},
		{12345678, "1,23,456.78"},
		{-1234567890, "-1,23,45,678.90"},
		{math.MinInt64, "-92,23,37,20,36,85,47,758.08"},
	}
	for _, c := range cases {
		if got := c.in.String(); got != c.want {
			t.Errorf("Paise(%d).String() = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestRoundTrip(t *testing.T) {
	for _, p := range []Paise{0, 1, -1, 99, 100, 12345678, -987654321, math.MaxInt64} {
		got, err := Parse(p.String())
		if err != nil || got != p {
			t.Errorf("Parse(%q) = %d, %v; want %d", p.String(), got, err, p)
		}
	}
}
