// Package form26as reads the annual tax statement downloaded from TRACES as text: Form 26AS
// (Income-tax Act 1961) or Form 168 (Income-tax Act 2025, from tax year 2026-27). The text file
// is what is inside the password-protected zip TRACES gives; the user unzips it first.
//
// The layout comes from two open-source readers of real downloads (AayDocCapio and itr-agent);
// no client file was used. Fields are separated by "^". The file starts with a title line, then
// a line of header names and a line of their values (PAN, "Financial Year" or "Tax Year", ...).
// Each part starts with a line such as "^PART-I - ..." (26AS) or "^PART I - ..." (Form 168).
// In Parts I (TDS) and VI (TCS) a line of column names is followed by one line per deductor
// (starting with its serial number) and, after the detail column names (starting "^Sr. No."),
// one line per entry (starting "^" and the entry's serial number). Columns are found by name,
// so a column moving does not matter; a column missing stops the read.
//
// Only Parts I and VI are read; the other parts are counted and reported as not read. A
// deductor's totals must equal the sum of its entries, or the file is refused.
package form26as

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/money"
)

// ErrNotStatement is wrapped by every error about the file's content.
var ErrNotStatement = errors.New("form26as: not a Form 26AS or Form 168 text file")

// Statement is what was read from one file.
type Statement struct {
	Form      string // "26AS" or "168"
	PAN       string
	Year      string // the financial year (26AS) or tax year (168), such as "2026-27"
	Deductors []Deductor
	Unread    map[string]int // parts not read, with their number of lines that hold data
}

// Deductor is a deductor (Part I) or collector (Part VI) with its totals and entries.
type Deductor struct {
	Part      string // "I" or "VI"
	Name      string
	TAN       string
	Amount    money.Paise // total amount paid or credited (debited for TCS)
	Tax       money.Paise // total tax deducted or collected
	Deposited money.Paise // total TDS or TCS deposited
	Entries   []Entry
}

// Entry is one transaction of a deductor.
type Entry struct {
	Section         string // "194C" in 26AS, a four-digit code such as "1024" in Form 168
	TransactionDate time.Time
	Status          string     // booking status: F, U, P, O, M or Z
	BookingDate     *time.Time // nil when not booked yet
	Remarks         string
	Amount          money.Paise
	Tax             money.Paise
	Deposited       money.Paise
}

var (
	partRe  = regexp.MustCompile(`(?i)^\^PART[-\s]*(X\s*\(([ab])\)|([IVX]+))\s*[-–(\s^]`)
	panRe   = regexp.MustCompile(`^[A-Z]{5}[0-9]{4}[A-Z]$`)
	tanRe   = regexp.MustCompile(`^[A-Z]{4}[0-9]{5}[A-Z]$`)
	yearRe  = regexp.MustCompile(`^([0-9]{4})-([0-9]{2})$`)
	serial  = regexp.MustCompile(`^[0-9]+$`)
	entryNo = regexp.MustCompile(`^[0-9]+(\.[0-9]+)*$`)
	noneRe  = regexp.MustCompile(`(?i)No Transactions Present`)
)

// columns of Parts I and VI, by the names TRACES prints (after norm).
type layout struct {
	name, tan, total, totalTax, totalDep string // deductor line
	amount, tax, dep                     string // entry line
}

var layouts = map[string]layout{
	"I": {"Name of Deductor", "TAN of Deductor", "Total Amount Paid / Credited(Rs.)", "Total Tax Deducted(Rs.)",
		"Total TDS Deposited(Rs.)", "Amount Paid / Credited(Rs.)", "Tax Deducted(Rs.)", "TDS Deposited(Rs.)"},
	"VI": {"Name of Collector", "TAN of Collector", "Total Amount Paid / Debited(Rs.)", "Total Tax Collected(Rs.)",
		"Total TCS Deposited(Rs.)", "Amount Paid / Debited(Rs.)", "Tax Collected(Rs.)", "TCS Deposited(Rs.)"},
}

// Parse reads the text of a Form 26AS or Form 168 file.
func Parse(data []byte) (Statement, error) {
	if !utf8.Valid(data) {
		return Statement{}, fmt.Errorf("%w: it is not UTF-8 text", ErrNotStatement)
	}
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	s, next, err := header(lines)
	if err != nil {
		return Statement{}, err
	}

	parts := map[string][]numbered{}
	var order []string
	current := ""
	for i := next; i < len(lines); i++ {
		if m := partRe.FindStringSubmatch(lines[i]); m != nil {
			current = strings.ToUpper(m[3])
			if m[2] != "" {
				current = "X(" + strings.ToLower(m[2]) + ")"
			}
			if _, seen := parts[current]; seen {
				return Statement{}, fmt.Errorf("%w: Part %s appears twice", ErrNotStatement, current)
			}
			parts[current] = nil
			order = append(order, current)
			continue
		}
		if current != "" {
			parts[current] = append(parts[current], numbered{i + 1, lines[i]})
		}
	}
	for _, p := range []string{"I", "VI"} {
		if _, ok := parts[p]; !ok {
			return Statement{}, fmt.Errorf("%w: it has no Part %s", ErrNotStatement, p)
		}
	}
	s.Unread = map[string]int{}
	for _, p := range order {
		if p == "I" || p == "VI" {
			ds, err := readPart(p, parts[p])
			if err != nil {
				return Statement{}, err
			}
			s.Deductors = append(s.Deductors, ds...)
			continue
		}
		if n := dataLines(parts[p]); n > 0 {
			s.Unread[p] = n
		}
	}
	return s, nil
}

type numbered struct {
	no   int
	text string
}

// header finds the line of header names (the first one with "PAN" among at least five fields)
// in the first lines, and reads the values on the line after it.
func header(lines []string) (Statement, int, error) {
	for i := 0; i < len(lines) && i < 6; i++ {
		names := fields(lines[i])
		if len(names) < 5 || !hasPAN(names) || i+1 >= len(lines) {
			continue
		}
		values := fields(lines[i+1])
		h := map[string]string{}
		for j, n := range names {
			if j < len(values) && n != "" {
				h[n] = values[j]
			}
		}
		s := Statement{Form: "26AS", PAN: strings.ToUpper(h["Permanent Account Number (PAN)"]), Year: h["Financial Year"]}
		if ty, ok := h["Tax Year"]; ok {
			s.Form, s.Year = "168", ty
		}
		if !panRe.MatchString(s.PAN) {
			return Statement{}, 0, fmt.Errorf("%w: the PAN in its header (%q) is not a PAN", ErrNotStatement, s.PAN)
		}
		if m := yearRe.FindStringSubmatch(s.Year); m == nil || !nextYear(m[1], m[2]) {
			return Statement{}, 0, fmt.Errorf("%w: the year in its header (%q) is not a year such as 2026-27", ErrNotStatement, s.Year)
		}
		return s, i + 2, nil
	}
	return Statement{}, 0, fmt.Errorf("%w: it has no header with the PAN; download the Text format from TRACES and unzip it", ErrNotStatement)
}

func hasPAN(names []string) bool {
	for _, n := range names {
		if n == "Permanent Account Number (PAN)" {
			return true
		}
	}
	return false
}

func nextYear(start, end string) bool {
	return len(start) == 4 && (int(start[2]-'0')*10+int(start[3]-'0')+1)%100 == int(end[0]-'0')*10+int(end[1]-'0')
}

// readPart reads Part I or VI.
func readPart(part string, lines []numbered) ([]Deductor, error) {
	l := layouts[part]
	fail := func(no int, format string, a ...any) error {
		where := fmt.Sprintf("Part %s", part)
		if no > 0 {
			where += fmt.Sprintf(", line %d", no)
		}
		return fmt.Errorf("%w: %s: %s", ErrNotStatement, where, fmt.Sprintf(format, a...))
	}

	var summary, detail map[string]int
	var out []Deductor
	var cur *Deductor
	for _, ln := range lines {
		f := fields(ln.text)
		switch {
		case strings.TrimSpace(strings.ReplaceAll(ln.text, "^", "")) == "":
			continue
		case noneRe.MatchString(ln.text):
			if len(out) > 0 || summary != nil {
				return nil, fail(ln.no, "it says there are no transactions, but it has some")
			}
			return nil, nil
		case summary == nil:
			summary = index(f)
			for _, c := range []string{l.name, l.tan, l.total, l.totalTax, l.totalDep} {
				if _, ok := summary[c]; !ok {
					return nil, fail(ln.no, "it has no %q column; the layout is not recognised", c)
				}
			}
		case len(f) > 1 && f[0] == "" && (f[1] == "Sr. No." || f[1] == "S.No."):
			if detail == nil {
				detail = index(f)
				for _, c := range []string{"Section", "Transaction Date", "Status of Booking", "Date of Booking", "Remarks", l.amount, l.tax, l.dep} {
					if _, ok := detail[c]; !ok {
						return nil, fail(ln.no, "it has no %q column; the layout is not recognised", c)
					}
				}
			}
		case serial.MatchString(f[0]):
			d := Deductor{Part: part, Name: get(f, summary, l.name), TAN: strings.ToUpper(get(f, summary, l.tan))}
			if !tanRe.MatchString(d.TAN) {
				return nil, fail(ln.no, "the TAN %q is not a TAN", d.TAN)
			}
			var err error
			for _, a := range []struct {
				col string
				p   *money.Paise
			}{{l.total, &d.Amount}, {l.totalTax, &d.Tax}, {l.totalDep, &d.Deposited}} {
				if *a.p, err = amount(get(f, summary, a.col)); err != nil {
					return nil, fail(ln.no, "%s: %v", a.col, err)
				}
			}
			out = append(out, d)
			cur = &out[len(out)-1]
		case len(f) > 1 && f[0] == "" && entryNo.MatchString(f[1]):
			if cur == nil || detail == nil {
				return nil, fail(ln.no, "an entry comes before its deductor")
			}
			e, err := entry(f, detail, l)
			if err != nil {
				return nil, fail(ln.no, "%v", err)
			}
			cur.Entries = append(cur.Entries, e)
		default:
			return nil, fail(ln.no, "the line was not understood")
		}
	}
	for _, d := range out {
		var amt, tax, dep money.Paise
		for _, e := range d.Entries {
			amt, tax, dep = amt+e.Amount, tax+e.Tax, dep+e.Deposited
		}
		if amt != d.Amount || tax != d.Tax || dep != d.Deposited {
			return nil, fail(0, "the totals of TAN %s (%s, %s, %s) differ from the sum of its entries (%s, %s, %s)",
				d.TAN, d.Amount, d.Tax, d.Deposited, amt, tax, dep)
		}
	}
	return out, nil
}

func entry(f []string, cols map[string]int, l layout) (Entry, error) {
	e := Entry{Section: get(f, cols, "Section"), Status: get(f, cols, "Status of Booking"), Remarks: dash(get(f, cols, "Remarks"))}
	if e.Section == "" {
		return Entry{}, errors.New("an entry has no section")
	}
	td, err := date(get(f, cols, "Transaction Date"))
	if err != nil || td == nil {
		return Entry{}, fmt.Errorf("transaction date %q is not a date", get(f, cols, "Transaction Date"))
	}
	e.TransactionDate = *td
	if e.BookingDate, err = date(get(f, cols, "Date of Booking")); err != nil {
		return Entry{}, fmt.Errorf("date of booking %q is not a date", get(f, cols, "Date of Booking"))
	}
	for _, a := range []struct {
		col string
		p   *money.Paise
	}{{l.amount, &e.Amount}, {l.tax, &e.Tax}, {l.dep, &e.Deposited}} {
		if *a.p, err = amount(get(f, cols, a.col)); err != nil {
			return Entry{}, fmt.Errorf("%s: %v", a.col, err)
		}
	}
	return e, nil
}

// dataLines counts the lines of a part that hold data: not blank, not "No Transactions Present".
func dataLines(lines []numbered) int {
	n := 0
	for _, ln := range lines {
		f := fields(ln.text)
		if strings.Join(f, "") == "" || noneRe.MatchString(ln.text) {
			continue
		}
		if serial.MatchString(f[0]) || (len(f) > 1 && f[0] == "" && entryNo.MatchString(f[1])) {
			n++
		}
	}
	return n
}

// fields splits a line at "^", trims each field and normalises column names: "(₹)" (also as
// the mis-decoded "(â¹)") becomes "(Rs.)", footnote stars go, and Form 168's "Section Code"
// becomes "Section".
func fields(line string) []string {
	f := strings.Split(line, "^")
	for i, v := range f {
		v = strings.TrimSpace(v)
		v = strings.NewReplacer("(₹)", "(Rs.)", "(â¹)", "(Rs.)").Replace(v)
		v = strings.TrimRight(v, "*")
		if v == "Section Code" {
			v = "Section"
		}
		f[i] = v
	}
	return f
}

func index(f []string) map[string]int {
	m := map[string]int{}
	for i, v := range f {
		if _, dup := m[v]; v != "" && !dup {
			m[v] = i
		}
	}
	return m
}

func get(f []string, cols map[string]int, name string) string {
	if i, ok := cols[name]; ok && i < len(f) {
		return f[i]
	}
	return ""
}

func dash(s string) string {
	if s == "-" {
		return ""
	}
	return s
}

// amount reads "1,23,456.00", "-1500.00" or "(1500.00)" (a reversal) into paise. A blank
// amount is refused, never read as zero.
func amount(s string) (money.Paise, error) {
	s = strings.TrimSpace(s)
	neg := strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")")
	if neg {
		s = s[1 : len(s)-1]
	}
	if s == "" || s == "-" {
		return 0, errors.New("the amount is blank")
	}
	p, err := money.Parse(s)
	if err != nil {
		return 0, fmt.Errorf("%q is not an amount", s)
	}
	if neg {
		p = -p
	}
	return p, nil
}

// date reads "15-Jun-2026" (or "15-06-2026"); "" and "-" are no date.
func date(s string) (*time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" || s == "-" {
		return nil, nil
	}
	for _, layout := range []string{"02-Jan-2006", "02-01-2006", "02/01/2006"} {
		if t, err := time.Parse(layout, s); err == nil {
			return &t, nil
		}
	}
	return nil, fmt.Errorf("%q is not a date", s)
}
