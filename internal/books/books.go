// Package books loads the synced books (package tally stores them) for a period, in the shape the
// form builders and reconciliations use: vouchers with their lines, each line's ledger category
// and, on sales and purchase lines, the GST rate Tally holds for the ledger or its stock items.
package books

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/dbgen"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/money"
)

// Voucher is a voucher that counts in the books (not deleted, cancelled or optional).
type Voucher struct {
	ID           int64
	GUID         string // Tally's GUID of the voucher
	BaseType     string // Tally's base voucher type: Sales, Purchase, Credit Note, Debit Note, Journal, ...
	Type         string // the voucher type's own name
	Number       string
	Date         time.Time
	Reference    string     // the supplier's invoice number on a purchase
	RefDate      *time.Time // its date, when Tally has one
	Party        string
	PartyGSTIN   string
	PartyRegType string // the party ledger's GST registration type: Regular, Composition, Unregistered/Consumer, ...
	POS          string // GST state code of the place of supply; "" when Tally has none
	Lines        []Line
}

// Line is a voucher line. Amounts are signed as Tally signs them: debit negative, credit
// positive. RateBP is the GST rate in basis points (18% = 1800) on lines whose ledger or stock
// items carry one, else 0.
type Line struct {
	Ledger   string
	GUID     string
	Category string // the ledger category code (sales, purchase, gst_igst, tds, ...); "" when none
	Amount   money.Paise
	RateBP   int64
	IsParty  bool
}

// Load returns the vouchers dated from from to to (both included), in date order.
func Load(ctx context.Context, q *dbgen.Queries, companyID int64, from, to time.Time) ([]Voucher, error) {
	ps, pe := pgDate(from), pgDate(to)
	rateRows, err := q.CompanyGSTRates(ctx, companyID)
	if err != nil {
		return nil, err
	}
	type rate struct {
		from time.Time
		bp   int64
	}
	rates := map[string][]rate{}
	for _, r := range rateRows {
		rates[r.MasterGuid] = append(rates[r.MasterGuid], rate{r.ApplicableFrom.Time, int64(r.IgstBp)})
	}
	rateOn := func(guid string, d time.Time) int64 {
		var bp int64
		for _, r := range rates[guid] { // in date order
			if !r.from.After(d) {
				bp = r.bp
			}
		}
		return bp
	}
	itemRows, err := q.VoucherItemsInPeriod(ctx, dbgen.VoucherItemsInPeriodParams{CompanyID: companyID, PeriodStart: ps, PeriodEnd: pe})
	if err != nil {
		return nil, err
	}
	items := map[int64]map[string][]string{} // voucher, ledger: stock item GUIDs
	for _, it := range itemRows {
		if items[it.VoucherID] == nil {
			items[it.VoucherID] = map[string][]string{}
		}
		items[it.VoucherID][it.LedgerName] = append(items[it.VoucherID][it.LedgerName], it.ItemGuid)
	}
	rows, err := q.VoucherLinesInPeriod(ctx, dbgen.VoucherLinesInPeriodParams{CompanyID: companyID, PeriodStart: ps, PeriodEnd: pe})
	if err != nil {
		return nil, err
	}
	var out []Voucher
	var lastID int64
	for _, r := range rows {
		if r.VoucherID != lastID {
			out = append(out, Voucher{ID: r.VoucherID, GUID: r.VoucherGuid, BaseType: r.BaseType, Type: r.VoucherType, Number: r.VoucherNumber,
				Date: r.VoucherDate.Time, Reference: r.Reference, RefDate: dateOrNil(r.ReferenceDate), Party: r.PartyName, PartyGSTIN: r.PartyGstin,
				PartyRegType: r.PartyRegType, POS: r.PlaceOfSupply})
			lastID = r.VoucherID
		}
		v := &out[len(out)-1]
		l := Line{Ledger: r.LedgerName, GUID: r.LedgerGuid, Category: r.Category, Amount: money.Paise(r.AmountPaise),
			IsParty: r.PartyName != "" && r.LedgerName == r.PartyName}
		if l.Category == "sales" || l.Category == "purchase" {
			l.RateBP = rateOn(r.LedgerGuid, v.Date)
			if l.RateBP == 0 {
				l.RateBP = singleRate(items[r.VoucherID][r.LedgerName], func(g string) int64 { return rateOn(g, v.Date) })
			}
		}
		v.Lines = append(v.Lines, l)
	}
	return out, nil
}

// singleRate is the rate all the items share, or 0 when they have none or several.
func singleRate(guids []string, rate func(string) int64) int64 {
	var bp int64
	for _, g := range guids {
		r := rate(g)
		if r == 0 || (bp != 0 && r != bp) {
			return 0
		}
		bp = r
	}
	return bp
}

// Has reports whether the voucher has a line of one of the categories.
func (v Voucher) Has(categories ...string) bool {
	for _, l := range v.Lines {
		for _, c := range categories {
			if l.Category == c {
				return true
			}
		}
	}
	return false
}

// Sum adds the lines of the categories.
func (v Voucher) Sum(categories ...string) money.Paise {
	var s money.Paise
	for _, l := range v.Lines {
		for _, c := range categories {
			if l.Category == c {
				s += l.Amount
			}
		}
	}
	return s
}

// PartyAmount is the party line's amount (0 when the voucher has no party line).
func (v Voucher) PartyAmount() money.Paise {
	var s money.Paise
	for _, l := range v.Lines {
		if l.IsParty {
			s += l.Amount
		}
	}
	return s
}

func pgDate(t time.Time) pgtype.Date { return pgtype.Date{Time: t, Valid: true} }

func dateOrNil(d pgtype.Date) *time.Time {
	if !d.Valid {
		return nil
	}
	return &d.Time
}

// MonthRange returns the first and last day of a "YYYY-MM" month.
func MonthRange(period string) (time.Time, time.Time, error) {
	start, err := time.Parse("2006-01", period)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	return start, start.AddDate(0, 1, -1), nil
}
