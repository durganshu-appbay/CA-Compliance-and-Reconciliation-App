package tds

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/books"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/compliance"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/dbgen"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/money"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tally"
)

// ErrNoForm168 means no Form 26AS or Form 168 is uploaded for the year.
var ErrNoForm168 = errors.New("tds: no Form 26AS or Form 168 has been uploaded for this financial year")

// Issue is a difference or note of the TDS checks, in the shape reconciliation stores.
type Issue struct {
	Kind, Field, Key, Message string
	Books, Other              *money.Paise
	BooksSource, OtherSource  string
}

// Issue kinds.
const (
	KindRateDiffers   = "tds_rate_differs"
	KindNote          = "note"
	Kind168Differs    = "form168_differs"
	Kind168NotInBooks = "form168_not_in_books"
	Kind168NotIn168   = "form168_not_in_168"
	Kind168Total      = "form168_total_differs"
	match168Percent   = 40 // the least pg_trgm similarity of a deductor's and a party's names
)

// RateIssues checks the rate of the month's deductions ("YYYY-MM").
func RateIssues(ctx context.Context, q *dbgen.Queries, firmID, companyID int64, month time.Time) ([]Issue, error) {
	vs, err := books.Load(ctx, q, companyID, month, month.AddDate(0, 1, -1))
	if err != nil {
		return nil, err
	}
	pans, err := ledgerPANs(ctx, q, companyID)
	if err != nil {
		return nil, err
	}
	ds, _ := Read(vs, pans)
	sections, err := sectionMap(ctx, q, companyID)
	if err != nil {
		return nil, err
	}
	set, err := compliance.Load(ctx, q, firmID, "")
	if err != nil {
		return nil, err
	}
	// The rate in force on the deduction's date; a rate for the deductee's kind before "any".
	rateFor := func(sec, kind string, on time.Time) (int64, bool) {
		if bp, _, ok := set.Amount("tds."+sec+"."+kind, on); ok {
			return bp, true
		}
		bp, _, ok := set.Amount("tds."+sec+".any", on)
		return bp, ok
	}
	// Without a PAN: the section's own least rate if it has one (5% for 1031, 1035), else 20%.
	noPAN := func(sec string, on time.Time) (int64, bool) {
		if bp, _, ok := set.Amount("tds_no_pan."+sec, on); ok {
			return bp, true
		}
		bp, _, ok := set.Amount("rate.tds_no_pan_rate", on)
		return bp, ok
	}
	var out []Issue
	for _, r := range CheckRates(ds, func(g string) string { return sections[g] }, rateFor, noPAN) {
		d := r.Deduction
		key := d.Voucher + "|" + d.Ledger
		if !r.Checked {
			out = append(out, Issue{Kind: KindNote, Key: key, Message: fmt.Sprintf("TDS on %s to %s was not checked: %s.", d.Voucher, d.Party, r.Reason)})
			continue
		}
		tax, exp := d.Tax, r.Expected
		msg := fmt.Sprintf("TDS on %s to %s: %s deducted on %s; at %s (section %s) it is %s, so it differs by %s.",
			d.Voucher, d.Party, tax, d.Amount, percent(r.RateBP), r.Section, exp, absPaise(tax-exp))
		if r.Reason != "" {
			msg += " " + upper(r.Reason) + "."
		}
		out = append(out, Issue{Kind: KindRateDiffers, Field: "tax", Key: key, Books: &tax, Other: &exp,
			BooksSource: d.Voucher + ", ledger " + d.Ledger, OtherSource: "Rate for section " + r.Section + " (data, needs CA check)", Message: msg})
	}
	return out, nil
}

// Receivable is TDS a customer deducted, as the books hold it.
type Receivable struct {
	Party, Source string
	Amount        money.Paise
}

// Form168Issues compares the TDS customers deducted in the books (ledgers of the TDS receivable
// category) for a financial year with Form 168 (or 26AS) Part I of the same year, deductor by
// deductor. Deductors and parties pair when their names are at least 40% alike (pg_trgm).
// [ASSUMPTION] needs CA check.
func Form168Issues(ctx context.Context, q *dbgen.Queries, companyID int64, fyText string,
	sim func(left, right []string) (map[[2]int]int, error)) ([]Issue, error) {
	fy, err := tally.ParseFY(fyText)
	if err != nil {
		return nil, err
	}
	readID, err := q.CurrentForm168Read(ctx, dbgen.CurrentForm168ReadParams{CompanyID: companyID, Period: fy.String()})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNoForm168
	}
	if err != nil {
		return nil, err
	}
	entries, err := q.TDSEntriesOfRead(ctx, readID)
	if err != nil {
		return nil, err
	}
	vs, err := books.Load(ctx, q, companyID, fy.Start, fy.End().AddDate(0, 0, -1))
	if err != nil {
		return nil, err
	}
	var recs []Receivable
	for _, v := range vs {
		for _, l := range v.Lines {
			if l.Category == "tds_receivable" {
				recs = append(recs, Receivable{Party: v.Party, Amount: -l.Amount,
					Source: fmt.Sprintf("Tally %s %s, %s", v.Type, v.Number, v.Date.Format("02-01-2006"))})
			}
		}
	}
	type deductor struct {
		name, tan string
		total     money.Paise
		notFinal  int
	}
	var ded []*deductor
	byTAN := map[string]*deductor{}
	for _, e := range entries {
		if e.Part != "I" {
			continue
		}
		d := byTAN[e.Tan]
		if d == nil {
			d = &deductor{name: e.DeductorName, tan: e.Tan}
			byTAN[e.Tan] = d
			ded = append(ded, d)
		}
		d.total += money.Paise(e.DepositedPaise)
		if e.BookingStatus != "F" && e.BookingStatus != "" {
			d.notFinal++
		}
	}
	type party struct {
		name    string
		total   money.Paise
		sources []string
	}
	var parties []*party
	byName := map[string]*party{}
	for _, r := range recs {
		p := byName[r.Party]
		if p == nil {
			p = &party{name: r.Party}
			byName[r.Party] = p
			parties = append(parties, p)
		}
		p.total += r.Amount
		p.sources = append(p.sources, r.Source)
	}
	var out []Issue
	matched := map[*party]bool{}
	if len(ded) > 0 && len(parties) > 0 {
		left, right := make([]string, len(ded)), make([]string, len(parties))
		for i, d := range ded {
			left[i] = strings.ToUpper(d.name)
		}
		for j, p := range parties {
			right[j] = strings.ToUpper(p.name)
		}
		scores, err := sim(left, right)
		if err != nil {
			return nil, err
		}
		for i, d := range ded {
			best, bestScore := -1, match168Percent-1
			for j, p := range parties {
				if !matched[p] && scores[[2]int{i + 1, j + 1}] > bestScore {
					best, bestScore = j, scores[[2]int{i + 1, j + 1}]
				}
			}
			if best < 0 {
				continue
			}
			p := parties[best]
			matched[p] = true
			if p.total != d.total {
				b, o := p.total, d.total
				out = append(out, Issue{Kind: Kind168Differs, Field: "tds", Key: d.tan, Books: &b, Other: &o,
					BooksSource: "Books: TDS receivable from " + p.name, OtherSource: "Form 168 Part I: " + d.name + " (" + d.tan + ")",
					Message: fmt.Sprintf("TDS deducted by %s differs by %s: the books have %s, Form 168 has %s.", d.name, absPaise(b-o), b, o)})
			}
			d.name = "" // paired
		}
	}
	var booksTotal, formTotal money.Paise
	for _, d := range ded {
		formTotal += d.total
		if d.notFinal > 0 {
			out = append(out, Issue{Kind: KindNote, Key: d.tan,
				Message: fmt.Sprintf("Form 168 shows %d entries of TAN %s not yet final (status U, P or O); their credit may not be given.", d.notFinal, d.tan)})
		}
		if d.name != "" {
			o := d.total
			out = append(out, Issue{Kind: Kind168NotInBooks, Field: "tds", Key: d.tan, Other: &o, OtherSource: "Form 168 Part I: " + d.name + " (" + d.tan + ")",
				Message: fmt.Sprintf("Form 168 shows %s of TDS deducted by %s, which is not in the books.", o, d.name)})
		}
	}
	sort.SliceStable(parties, func(i, j int) bool { return parties[i].name < parties[j].name })
	for _, p := range parties {
		booksTotal += p.total
		if !matched[p] {
			b := p.total
			out = append(out, Issue{Kind: Kind168NotIn168, Field: "tds", Key: "party|" + p.name, Books: &b,
				BooksSource: strings.Join(p.sources, "; "),
				Message:     fmt.Sprintf("The books have %s of TDS deducted by %s, which Form 168 does not show.", b, p.name)})
		}
	}
	if booksTotal != formTotal {
		b, o := booksTotal, formTotal
		out = append(out, Issue{Kind: Kind168Total, Field: "tds", Key: "year", Books: &b, Other: &o,
			BooksSource: "Books: TDS receivable for " + fy.String(), OtherSource: "Form 168 Part I for " + fy.String(),
			Message: fmt.Sprintf("TDS for the year differs by %s.", absPaise(b-o))})
	}
	return out, nil
}

func percent(bp int64) string {
	if bp%100 == 0 {
		return fmt.Sprintf("%d%%", bp/100)
	}
	return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%d.%02d", bp/100, bp%100), "0"), ".") + "%"
}

func absPaise(p money.Paise) money.Paise {
	if p < 0 {
		return -p
	}
	return p
}

func upper(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
