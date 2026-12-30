// Package gstr3b reads the PDF of a filed GSTR-3B downloaded from the GST portal.
//
// [ASSUMPTION] No public copy of a filed GSTR-3B PDF exists, so the reader follows the notified
// FORM GSTR-3B (CGST Rules, rule 61(5)): header with Year, Period (or Month) and GSTIN, then
// Tables 3.1, 3.1.1, 3.2, 4, 5, 5.1 and 6.1. Row labels are matched by their text, in both the
// 2017 wording and the wording after the 2022 amendment (as in the portal's user manual). It
// needs checking on the first real filed PDF.
//
// Nothing is guessed. An amount must be printed with two decimal places; a cell that applies to
// its row but holds no amount, and every cell of a row or table that is not found, is returned
// blank (nil) so the screen can highlight it. A file with no GSTR-3B title, no GSTIN or period,
// or fewer than four of the tables is refused as "layout not recognised".
package gstr3b

import (
	"context"
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/money"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/portal/pdftext"
)

// ErrNotGSTR3B is wrapped by every error about the file's content.
var ErrNotGSTR3B = errors.New("gstr3b: not a filed GSTR-3B")

// Return is what was read from one GSTR-3B PDF.
type Return struct {
	GSTIN  string
	Period string // "YYYY-MM"
	Values []Value
	// NotFound lists the tables and rows that were not found, such as "3.1.1" or "4 D1"; all
	// their cells are in Values as blanks.
	NotFound []string
}

// Value is one cell. Paise is nil when the cell is blank. Place is the place of supply, for
// Table 3.2 only.
type Value struct {
	Table, Row, Column string
	Label              string // the row label as printed (its first line), "" if not found
	Place              string
	Paise              *money.Paise
}

// Blanks counts the cells that are blank.
func (r Return) Blanks() int {
	n := 0
	for _, v := range r.Values {
		if v.Paise == nil {
			n++
		}
	}
	return n
}

type column struct {
	key   string
	words []string // header words, lower case; the first one found gives the column's place
}

type row struct {
	key   string
	label *regexp.Regexp // matched against the start of the line, in lower case
	cols  []string       // the columns that apply; none for a heading such as "(A) ITC Available"
}

type table struct {
	key   string
	title *regexp.Regexp
	cols  []column
	rows  []row
}

func re(s string) *regexp.Regexp { return regexp.MustCompile(s) }

var (
	taxable = column{"taxable", []string{"taxable", "value"}}
	igst    = column{"igst", []string{"integrated"}}
	cgst    = column{"cgst", []string{"central"}}
	sgst    = column{"sgst", []string{"state/ut"}}
	cess    = column{"cess", []string{"cess"}}
	all5    = []string{"taxable", "igst", "cgst", "sgst", "cess"}
	tax4    = []string{"igst", "cgst", "sgst", "cess"}
	place   = column{"place", []string{"place", "supply"}}
)

// tables in the order they are printed.
var tables = []table{
	{"3.1", re(`^3\.1 (details of outward|tax on outward)`), []column{taxable, igst, cgst, sgst, cess}, []row{
		{"a", re(`^\(a\) outward taxable supplies \(other than zero rated`), all5},
		{"b", re(`^\(b\) outward taxable supplies \(zero rated`), []string{"taxable", "igst", "cess"}},
		{"c", re(`^\(c\) other outward supplies`), []string{"taxable"}},
		{"d", re(`^\(d\) inward supplies \(liable to reverse charge`), all5},
		{"e", re(`^\(e\) non-gst outward supplies`), []string{"taxable"}},
	}},
	{"3.1.1", re(`^3\.1\.1 `), []column{taxable, igst, cgst, sgst, cess}, []row{
		{"i", re(`^\(i\) (for )?taxable supplies on which electronic commerce operator pays tax`), all5},
		{"ii", re(`^\(ii\) taxable supplies made by (the )?registered person through`), []string{"taxable"}},
	}},
	{"3.2", re(`^3\.2 `), []column{place, taxable, igst}, []row{
		{"unregistered", re(`^supplies made to unregistered persons`), []string{"taxable", "igst"}},
		{"composition", re(`^supplies made to composition taxable persons`), []string{"taxable", "igst"}},
		{"uin", re(`^supplies made to uin holders`), []string{"taxable", "igst"}},
	}},
	{"4", re(`^4\.? eligible itc`), []column{igst, cgst, sgst, cess}, []row{
		{"A", re(`^\(a\) itc available`), nil},
		{"A1", re(`^\(1\) import of goods`), tax4},
		{"A2", re(`^\(2\) import of services`), tax4},
		{"A3", re(`^\(3\) inward supplies (liable to reverse charge|on which tax is payable on reverse charge)`), tax4},
		{"A4", re(`^\(4\) (inward supplies from isd|credit received from isd)`), tax4},
		{"A5", re(`^\(5\) (all other itc|any other credit)`), tax4},
		{"B", re(`^\(?b\) itc reversed`), nil},
		{"B1", re(`^\(1\) as per rules? (38, )?42`), tax4},
		{"B2", re(`^\(2\) others`), tax4},
		{"C", re(`^\(?c\) net itc available`), tax4},
		{"D", re(`^\(?d\) (ineligible itc|other details)`), nil},
		{"D1", re(`^\(1\) (as per section 17\(5\)|itc reclaimed)`), tax4},
		{"D2", re(`^\(2\) (others|ineligible itc under section 16\(4\))`), tax4},
	}},
	{"5", re(`^5\.? (values of exempt|exempt)`), []column{{"inter", []string{"inter-state"}}, {"intra", []string{"intra-state"}}}, []row{
		{"composition_exempt_nil", re(`^from a supplier under composition scheme`), []string{"inter", "intra"}},
		{"non_gst", re(`^non[- ]gst supply`), []string{"inter", "intra"}},
	}},
	{"5.1", re(`^5\.1 interest`), []column{igst, cgst, sgst, cess}, []row{
		{"interest", re(`^interest`), tax4},
		{"late_fee", re(`^late fee`), []string{"cgst", "sgst"}},
	}},
	{"6.1", re(`^6(\.1)?\.? payment of tax`), []column{
		{"payable", []string{"payable"}},
		{"itc_igst", []string{"integrated"}}, {"itc_cgst", []string{"central"}},
		{"itc_sgst", []string{"state/ut"}}, {"itc_cess", []string{"cess"}},
		{"tds_tcs", []string{"tds/tcs", "tds./tcs"}},
		{"cash", []string{"cash"}}, {"interest", []string{"interest"}}, {"late_fee", []string{"late"}},
	}, []row{
		{"other", re(`^(non reverse charge|other than reverse charge)`), nil},
		{"igst", re(`^integrated tax`), []string{"payable", "itc_igst", "itc_cgst", "itc_sgst", "cash", "interest", "late_fee"}},
		{"cgst", re(`^central tax`), []string{"payable", "itc_igst", "itc_cgst", "cash", "interest", "late_fee"}},
		{"sgst", re(`^state/ut tax`), []string{"payable", "itc_igst", "itc_sgst", "cash", "interest", "late_fee"}},
		{"cess", re(`^cess`), []string{"payable", "itc_cess", "cash", "interest", "late_fee"}},
		{"reverse", re(`^reverse charge`), nil},
		{"rc_igst", re(`^integrated tax`), []string{"payable", "cash"}},
		{"rc_cgst", re(`^central tax`), []string{"payable", "cash"}},
		{"rc_sgst", re(`^state/ut tax`), []string{"payable", "cash"}},
		{"rc_cess", re(`^cess`), []string{"payable", "cash"}},
	}},
}

var (
	amountRe = re(`^(-|\()?[0-9][0-9,]*\.[0-9]{2}\)?$`)
	gstinRe  = re(`^[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z][1-9A-Z]Z[0-9A-Z]$`)
	yearRe   = re(`^(20[0-9]{2})-([0-9]{2})$`)
	months   = map[string]int{"january": 1, "february": 2, "march": 3, "april": 4, "may": 5, "june": 6, "july": 7,
		"august": 8, "september": 9, "october": 10, "november": 11, "december": 12}
)

// ReadPDF reads a filed GSTR-3B PDF.
func ReadPDF(ctx context.Context, data []byte) (Return, error) {
	lines, err := pdftext.Lines(ctx, data)
	if errors.Is(err, pdftext.ErrNotPDF) {
		return Return{}, fmt.Errorf("%w: the PDF could not be opened (is it password-protected?)", ErrNotGSTR3B)
	}
	if err != nil {
		return Return{}, err
	}
	return Parse(lines)
}

// Parse reads the lines of a filed GSTR-3B.
func Parse(lines []pdftext.Line) (Return, error) {
	texts := make([]string, len(lines))
	for i, l := range lines {
		texts[i] = norm(l.Text())
	}
	if !contains(texts, "gstr-3b") {
		return Return{}, fmt.Errorf("%w: it has no \"GSTR-3B\" title; the layout is not recognised", ErrNotGSTR3B)
	}

	// Find each table's title, in order.
	starts := make([]int, len(tables))
	from, found := 0, 0
	for t, tb := range tables {
		starts[t] = -1
		for i := from; i < len(texts); i++ {
			if tb.title.MatchString(texts[i]) {
				starts[t], from = i, i+1
				found++
				break
			}
		}
	}
	if found < 4 {
		return Return{}, fmt.Errorf("%w: only %d of its tables were found; the layout is not recognised", ErrNotGSTR3B, found)
	}
	first := len(lines)
	for _, s := range starts {
		if s >= 0 && s < first {
			first = s
		}
	}

	var r Return
	if err := r.header(lines[:first]); err != nil {
		return Return{}, err
	}
	for t, tb := range tables {
		if starts[t] < 0 {
			r.NotFound = append(r.NotFound, tb.key)
			r.blankTable(tb)
			continue
		}
		end := len(lines)
		for _, s := range starts[t+1:] {
			if s >= 0 {
				end = s
				break
			}
		}
		if err := r.readTable(tb, lines, texts, starts[t]+1, end); err != nil {
			return Return{}, err
		}
	}
	return r, nil
}

// header reads the GSTIN, year and month printed before the first table.
func (r *Return) header(lines []pdftext.Line) error {
	var year, month string
	for _, l := range lines {
		words := strings.Fields(norm(l.Text()))
		has := func(w string) bool {
			for _, x := range words {
				if strings.TrimRight(x, ".:") == w {
					return true
				}
			}
			return false
		}
		for _, w := range l.Words {
			t := strings.ToUpper(strings.Trim(w.Text, ".:,"))
			if r.GSTIN == "" && has("gstin") && gstinRe.MatchString(t) {
				r.GSTIN = t
			}
			if year == "" && has("year") && yearRe.MatchString(t) {
				year = t
			}
			if _, ok := months[strings.ToLower(t)]; month == "" && ok && (has("period") || has("month")) {
				month = strings.ToLower(t)
			}
		}
	}
	switch {
	case r.GSTIN == "":
		return fmt.Errorf("%w: no GSTIN was found in its header", ErrNotGSTR3B)
	case year == "" || month == "":
		return fmt.Errorf("%w: no year and month (such as 2026-27, April) were found in its header", ErrNotGSTR3B)
	}
	m := yearRe.FindStringSubmatch(year)
	start := int(m[1][0]-'0')*1000 + int(m[1][1]-'0')*100 + int(m[1][2]-'0')*10 + int(m[1][3]-'0')
	if (start+1)%100 != int(m[2][0]-'0')*10+int(m[2][1]-'0') {
		return fmt.Errorf("%w: the year %q is not a financial year", ErrNotGSTR3B, year)
	}
	mo := months[month]
	if mo <= 3 {
		start++
	}
	r.Period = fmt.Sprintf("%04d-%02d", start, mo)
	return nil
}

func (r *Return) blankTable(tb table) {
	for _, rw := range tb.rows {
		for _, c := range rw.cols {
			r.Values = append(r.Values, Value{Table: tb.key, Row: rw.key, Column: c})
		}
	}
}

// readTable reads the rows of one table from lines [from, end).
func (r *Return) readTable(tb table, lines []pdftext.Line, texts []string, from, end int) error {
	// Find the rows in order; a row is searched for after the one before it. A label can wrap
	// onto the next lines, with the row's amounts printed between them, so each line is matched
	// together with the words (not the amounts) of the three lines after it.
	wrapped := func(i int) string {
		var words []string
		for j := i; j < end && j < i+4; j++ {
			for _, w := range lines[j].Words {
				if !amountRe.MatchString(w.Text) {
					words = append(words, w.Text)
				}
			}
		}
		return norm(strings.Join(words, " "))
	}
	at := make([]int, len(tb.rows))
	cursor := from
	firstRow := end
	for k, rw := range tb.rows {
		at[k] = -1
		for i := cursor; i < end; i++ {
			if rw.label.MatchString(texts[i]) || (!allAmounts(texts[i]) && rw.label.MatchString(wrapped(i))) {
				at[k], cursor = i, i+1
				if i < firstRow {
					firstRow = i
				}
				break
			}
		}
	}
	centres := columnCentres(tb.cols, lines[from:firstRow])

	for k, rw := range tb.rows {
		if at[k] < 0 {
			if len(rw.cols) > 0 {
				r.NotFound = append(r.NotFound, tb.key+" "+rw.key)
				for _, c := range rw.cols {
					r.Values = append(r.Values, Value{Table: tb.key, Row: rw.key, Column: c})
				}
			}
			continue
		}
		stop := end
		for _, a := range at[k+1:] {
			if a >= 0 {
				stop = a
				break
			}
		}
		label := labelOf(lines[at[k]], centres)
		if tb.key == "3.2" {
			if err := r.readPlaces(tb, rw, label, lines[at[k]:stop], centres); err != nil {
				return err
			}
			continue
		}
		var nums []pdftext.Word
		for _, l := range lines[at[k]:stop] {
			for _, w := range l.Words {
				if amountRe.MatchString(w.Text) {
					nums = append(nums, w)
				}
			}
		}
		if len(rw.cols) == 0 {
			continue
		}
		cells, err := assign(nums, rw.cols, centres)
		if err != nil {
			return fmt.Errorf("%w: Table %s, row %q: %v", ErrNotGSTR3B, tb.key, label, err)
		}
		for _, c := range rw.cols {
			r.Values = append(r.Values, Value{Table: tb.key, Row: rw.key, Column: c, Label: label, Paise: cells[c]})
		}
	}
	return nil
}

// readPlaces reads the rows of Table 3.2: each line of the row that holds amounts is one place
// of supply, printed in the "Place of Supply" column.
func (r *Return) readPlaces(tb table, rw row, label string, lines []pdftext.Line, centres map[string]float64) error {
	pc, tc := centres["place"], centres["taxable"]
	for _, l := range lines {
		var nums []pdftext.Word
		var placeWords []string
		for _, w := range l.Words {
			mid := (w.Left + w.Right) / 2
			switch {
			case amountRe.MatchString(w.Text):
				nums = append(nums, w)
			case !math.IsNaN(pc) && !math.IsNaN(tc) && math.Abs(mid-pc) < math.Abs(mid-tc) && mid > pc-(tc-pc)/2:
				placeWords = append(placeWords, w.Text)
			}
		}
		if len(nums) == 0 {
			continue
		}
		place := strings.Join(placeWords, " ")
		if place == "" {
			return fmt.Errorf("%w: Table 3.2, row %q: an amount has no place of supply", ErrNotGSTR3B, label)
		}
		cells, err := assign(nums, rw.cols, centres)
		if err != nil {
			return fmt.Errorf("%w: Table 3.2, row %q: %v", ErrNotGSTR3B, label, err)
		}
		for _, c := range rw.cols {
			r.Values = append(r.Values, Value{Table: tb.key, Row: rw.key, Column: c, Label: label, Place: place, Paise: cells[c]})
		}
	}
	return nil
}

// allAmounts is true for a line that holds only amounts: a label cannot start there.
func allAmounts(text string) bool {
	for _, w := range strings.Fields(text) {
		if !amountRe.MatchString(w) {
			return false
		}
	}
	return true
}

// labelOf is the part of a row's first line left of every column heading: its label.
func labelOf(l pdftext.Line, centres map[string]float64) string {
	limit := math.Inf(1)
	for _, c := range centres {
		if !math.IsNaN(c) && c < limit {
			limit = c
		}
	}
	var words []string
	for _, w := range l.Words {
		if (w.Left+w.Right)/2 < limit && !amountRe.MatchString(w.Text) {
			words = append(words, w.Text)
		}
	}
	return strings.Join(words, " ")
}

// columnCentres finds each column's heading word in the lines between a table's title and its
// first row, and returns its middle (NaN when none is found). The lines are searched from the
// bottom up, because a long title can run onto a second line with the same words.
func columnCentres(cols []column, lines []pdftext.Line) map[string]float64 {
	out := map[string]float64{}
	for _, c := range cols {
		out[c.key] = math.NaN()
	search:
		for _, want := range c.words {
			for i := len(lines) - 1; i >= 0; i-- {
				l := lines[i]
				for _, w := range l.Words {
					if strings.ToLower(strings.Trim(w.Text, ".,:()")) == want {
						out[c.key] = (w.Left + w.Right) / 2
						break search
					}
				}
			}
		}
	}
	return out
}

// assign puts a row's amounts in its columns. When there are as many amounts as columns they
// go in order, left to right; when there are fewer, each goes to the column whose heading is
// nearest, and the columns left over stay blank. More amounts than columns is refused.
func assign(nums []pdftext.Word, cols []string, centres map[string]float64) (map[string]*money.Paise, error) {
	sort.SliceStable(nums, func(i, j int) bool { return nums[i].Left < nums[j].Left })
	if len(nums) > len(cols) {
		return nil, fmt.Errorf("it has %d amounts for %d columns", len(nums), len(cols))
	}
	out := map[string]*money.Paise{}
	put := func(c string, w pdftext.Word) error {
		if out[c] != nil {
			return fmt.Errorf("two amounts fall in one column (%s)", c)
		}
		p, err := amount(w.Text)
		if err != nil {
			return err
		}
		out[c] = &p
		return nil
	}
	if len(nums) == len(cols) {
		for i, w := range nums {
			if err := put(cols[i], w); err != nil {
				return nil, err
			}
		}
		return out, nil
	}
	for _, w := range nums {
		mid := (w.Left + w.Right) / 2
		best, dist := "", math.Inf(1)
		for _, c := range cols {
			if d := math.Abs(centres[c] - mid); d < dist {
				best, dist = c, d
			}
		}
		if best == "" {
			return nil, errors.New("its column headings were not found, so an amount cannot be placed")
		}
		if err := put(best, w); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// amount reads "1,23,456.00", "-12.00" or "(12.00)" into paise.
func amount(s string) (money.Paise, error) {
	neg := strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")")
	s = strings.Trim(s, "()")
	p, err := money.Parse(s)
	if err != nil {
		return 0, fmt.Errorf("%q is not an amount", s)
	}
	if neg {
		p = -p
	}
	return p, nil
}

// norm lower-cases a line, makes every dash a hyphen and squeezes spaces, and joins a comma or
// full stop to the word before it.
func norm(s string) string {
	s = strings.ToLower(strings.NewReplacer("–", "-", "—", "-", "\u00a0", " ").Replace(s))
	s = strings.Join(strings.Fields(s), " ")
	return strings.NewReplacer(" ,", ",", " .", ".").Replace(s)
}

func contains(texts []string, sub string) bool {
	for _, t := range texts {
		if strings.Contains(t, sub) {
			return true
		}
	}
	return false
}

// rowNames are the rows' labels as the form prints them (shortened), for a return typed in by
// hand when its PDF's layout is not recognised.
var rowNames = map[string]string{
	"3.1 a":                    "(a) Outward taxable supplies (other than zero rated, nil rated and exempted)",
	"3.1 b":                    "(b) Outward taxable supplies (zero rated)",
	"3.1 c":                    "(c) Other outward supplies (nil rated, exempted)",
	"3.1 d":                    "(d) Inward supplies (liable to reverse charge)",
	"3.1 e":                    "(e) Non-GST outward supplies",
	"3.1.1 i":                  "(i) Taxable supplies on which electronic commerce operator pays tax",
	"3.1.1 ii":                 "(ii) Taxable supplies made by the registered person through electronic commerce operator",
	"3.2 unregistered":         "Supplies made to unregistered persons",
	"3.2 composition":          "Supplies made to composition taxable persons",
	"3.2 uin":                  "Supplies made to UIN holders",
	"4 A1":                     "(A)(1) Import of goods",
	"4 A2":                     "(A)(2) Import of services",
	"4 A3":                     "(A)(3) Inward supplies liable to reverse charge",
	"4 A4":                     "(A)(4) Inward supplies from ISD",
	"4 A5":                     "(A)(5) All other ITC",
	"4 B1":                     "(B)(1) As per rules 38, 42 and 43 and section 17(5)",
	"4 B2":                     "(B)(2) Others",
	"4 C":                      "(C) Net ITC available (A) - (B)",
	"4 D1":                     "(D)(1) ITC reclaimed",
	"4 D2":                     "(D)(2) Ineligible ITC under section 16(4)",
	"5 composition_exempt_nil": "From a supplier under composition scheme, exempt and nil rated supply",
	"5 non_gst":                "Non-GST supply",
	"5.1 interest":             "Interest",
	"5.1 late_fee":             "Late fee",
	"6.1 igst":                 "Integrated tax (other than reverse charge)",
	"6.1 cgst":                 "Central tax (other than reverse charge)",
	"6.1 sgst":                 "State/UT tax (other than reverse charge)",
	"6.1 cess":                 "Cess (other than reverse charge)",
	"6.1 rc_igst":              "Integrated tax (reverse charge)",
	"6.1 rc_cgst":              "Central tax (reverse charge)",
	"6.1 rc_sgst":              "State/UT tax (reverse charge)",
	"6.1 rc_cess":              "Cess (reverse charge)",
}

// Blank is every cell of the form, blank and labelled, for a return typed in by hand. Table 3.2
// has one row per kind of supply, without places of supply.
func Blank() []Value {
	var r Return
	for _, tb := range tables {
		r.blankTable(tb)
	}
	for i, v := range r.Values {
		r.Values[i].Label = rowNames[v.Table+" "+v.Row]
	}
	return r.Values
}
