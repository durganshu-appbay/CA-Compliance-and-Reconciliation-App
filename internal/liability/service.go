package liability

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/books"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/companies"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/dbgen"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/money"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tally"
)

var (
	ErrNoBooks = errors.New("liability: the financial year has not been synced from Tally; sync it on the Books tab first")
	ErrNoRule  = errors.New("liability: a due date or interest rate is not entered")
)

// Head is one tax's ledger.
type Head struct {
	Tax    string  `json:"tax"`  // GST or TDS
	Head   string  `json:"head"` // igst, cgst, sgst, cess; or the TDS ledger's name
	Label  string  `json:"label"`
	Months []Month `json:"months"`
}

// View is a company's liability ledger for a financial year.
type View struct {
	FY    string   `json:"fy"`
	AsOf  string   `json:"asOf"`
	Heads []Head   `json:"heads"`
	Notes []string `json:"notes"`
}

type Service struct{ pool *pgxpool.Pool }

func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

// Get builds the ledger of a financial year ("2026-27") from the books of its latest sync, with
// interest worked out to asOf.
func (s *Service) Get(ctx context.Context, u auth.User, companyID int64, fy string, asOf time.Time) (View, error) {
	q := dbgen.New(s.pool)
	ok, err := q.CompanyInFirm(ctx, dbgen.CompanyInFirmParams{ID: companyID, FirmID: u.FirmID})
	if err != nil {
		return View{}, err
	}
	if !ok {
		return View{}, companies.ErrNotFound
	}
	return Build(ctx, q, companyID, fy, asOf)
}

// Build is Get without the firm check, for reconciliation.
func Build(ctx context.Context, q *dbgen.Queries, companyID int64, fyText string, asOf time.Time) (View, error) {
	fy, err := tally.ParseFY(fyText)
	if err != nil {
		return View{}, err
	}
	if _, err := q.LatestSyncOfYear(ctx, dbgen.LatestSyncOfYearParams{CompanyID: companyID, Fy: fy.String()}); errors.Is(err, pgx.ErrNoRows) {
		return View{}, ErrNoBooks
	} else if err != nil {
		return View{}, err
	}
	vs, err := books.Load(ctx, q, companyID, fy.Start, fy.End().AddDate(0, 0, -1))
	if err != nil {
		return View{}, err
	}
	months := make([]string, 12)
	for i := range months {
		months[i] = fy.Start.AddDate(0, i, 0).Format("2006-01")
	}
	gstDue, err := dueDates(ctx, q, "GSTR3B")
	if err != nil {
		return View{}, err
	}
	tdsDue, err := dueDates(ctx, q, "TDS_CHALLAN")
	if err != nil {
		return View{}, err
	}
	gstRate, err := rate(ctx, q, "gst_interest_late_payment")
	if err != nil {
		return View{}, err
	}
	tdsRate, err := rate(ctx, q, "tds_interest_late_payment")
	if err != nil {
		return View{}, err
	}
	v := View{FY: fy.String(), AsOf: asOf.Format("2006-01-02"), Notes: []string{}}

	// GST: each month's tax and credit from the books, set off; the cash left is due.
	var liab, cred [12]Taxes
	var paid [4][]Movement
	heads := []string{"gst_igst", "gst_cgst", "gst_sgst", "gst_cess"}
	for _, vc := range vs {
		i := monthIndex(fy.Start, vc.Date)
		for h, cat := range heads {
			for _, l := range vc.Lines {
				if l.Category != cat {
					continue
				}
				switch {
				case vc.BaseType == "Payment" && l.Amount < 0:
					paid[h] = append(paid[h], Movement{Date: vc.Date, Amount: -l.Amount, Source: ref(vc), VoucherID: vc.ID})
				case vc.Has("purchase"), l.Amount < 0 && !vc.Has("sales"):
					cred[i][h] -= l.Amount // input tax is a debit
				default:
					liab[i][h] += l.Amount // output tax is a credit
				}
			}
		}
	}
	var dues [4][]Movement
	var carried Taxes
	for i := range months {
		credit, tax := cred[i], liab[i]
		for h := range credit {
			credit[h] += carried[h]
			if credit[h] < 0 { // more credit reversed (purchase returns) than taken: it is tax to pay
				tax[h] -= credit[h]
				credit[h] = 0
			}
		}
		cash, left := SetOff(tax, credit)
		carried = left
		end := fy.Start.AddDate(0, i+1, -1)
		for h := range cash {
			if cash[h] != 0 {
				dues[h] = append(dues[h], Movement{Date: end, Amount: cash[h], Source: "GST of " + months[i] + " after ITC"})
			}
		}
	}
	gstInterest := func(amount money.Paise, deducted, due, paid time.Time) money.Paise {
		bp, ok := gstRate(due)
		if !ok {
			return 0
		}
		return DayRate(bp)(amount, deducted, due, paid)
	}
	labels := []string{"Integrated tax", "Central tax", "State/UT tax", "Cess"}
	for h, name := range []string{"igst", "cgst", "sgst", "cess"} {
		if len(dues[h]) == 0 && len(paid[h]) == 0 {
			continue
		}
		v.Heads = append(v.Heads, Head{Tax: "GST", Head: name, Label: "GST: " + labels[h],
			Months: Ledger(months, dues[h], paid[h], gstDue, gstInterest, asOf)})
	}
	if carried != (Taxes{}) {
		v.Notes = append(v.Notes, fmt.Sprintf("GST credit carried past the year: IGST %s, CGST %s, SGST %s, cess %s.",
			carried[igst], carried[cgst], carried[sgst], carried[cess]))
	}

	// TDS: each TDS ledger is a head. A credit to it is tax deducted; a debit on a Payment voucher
	// is tax paid; other debits reverse a deduction.
	tdsDues, tdsPaid := map[string][]Movement{}, map[string][]Movement{}
	var tdsNames []string
	seen := map[string]bool{}
	for _, vc := range vs {
		for _, l := range vc.Lines {
			if l.Category != "tds" {
				continue
			}
			if !seen[l.Ledger] {
				seen[l.Ledger] = true
				tdsNames = append(tdsNames, l.Ledger)
			}
			if vc.BaseType == "Payment" && l.Amount < 0 {
				tdsPaid[l.Ledger] = append(tdsPaid[l.Ledger], Movement{Date: vc.Date, Amount: -l.Amount, Source: ref(vc), VoucherID: vc.ID})
			} else {
				tdsDues[l.Ledger] = append(tdsDues[l.Ledger], Movement{Date: vc.Date, Amount: l.Amount, Source: ref(vc), VoucherID: vc.ID})
			}
		}
	}
	tdsInterest := func(amount money.Paise, deducted, due, paid time.Time) money.Paise {
		bp, ok := tdsRate(due)
		if !ok {
			return 0
		}
		return MonthRate(bp)(amount, deducted, due, paid)
	}
	for _, n := range tdsNames {
		v.Heads = append(v.Heads, Head{Tax: "TDS", Head: n, Label: "TDS: " + n,
			Months: Ledger(months, tdsDues[n], tdsPaid[n], tdsDue, tdsInterest, asOf)})
	}
	if len(tdsNames) == 0 {
		v.Notes = append(v.Notes, "No ledger has the TDS category, so there is no TDS here. Choose the category on the Books tab.")
	}
	return v, nil
}

// dueDates reads a form's monthly due-date rule and its extensions.
func dueDates(ctx context.Context, q *dbgen.Queries, form string) (func(string) time.Time, error) {
	raw, err := q.MonthAfterDueRule(ctx, form)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("%w: the due date of %s", ErrNoRule, form)
	}
	if err != nil {
		return nil, err
	}
	var p struct {
		Day      int `json:"day"`
		MarchDay int `json:"march_day"`
	}
	if err := json.Unmarshal(raw, &p); err != nil || p.Day == 0 {
		return nil, fmt.Errorf("%w: the due date of %s", ErrNoRule, form)
	}
	ext, err := q.DueDateExtensions(ctx, form)
	if err != nil {
		return nil, err
	}
	extended := map[string]time.Time{}
	for _, e := range ext {
		extended[e.PeriodStart.Time.Format("2006-01")] = e.NewDueDate.Time
	}
	return func(month string) time.Time {
		if d, ok := extended[month]; ok {
			return d
		}
		start, _ := time.Parse("2006-01", month)
		day := p.Day
		if start.Month() == time.March && p.MarchDay != 0 {
			day = p.MarchDay
		}
		return start.AddDate(0, 1, day-1)
	}, nil
}

// rate reads a tax rate's values; the function gives the one in force on a date.
func rate(ctx context.Context, q *dbgen.Queries, key string) (func(time.Time) (int64, bool), error) {
	rows, err := q.TaxRateValues(ctx, key)
	if err != nil {
		return nil, err
	}
	return func(d time.Time) (int64, bool) {
		for _, r := range rows {
			if (!r.EffectiveFrom.Valid || !d.Before(r.EffectiveFrom.Time)) && (!r.EffectiveTo.Valid || !d.After(r.EffectiveTo.Time)) {
				return r.Value.Int64, true
			}
		}
		return 0, false
	}, nil
}

func monthIndex(start, d time.Time) int {
	return (d.Year()*12 + int(d.Month())) - (start.Year()*12 + int(start.Month()))
}

func ref(v books.Voucher) string {
	return fmt.Sprintf("Tally %s %s, %s", v.Type, v.Number, v.Date.Format("02-01-2006"))
}
