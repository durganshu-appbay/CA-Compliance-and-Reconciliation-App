package tally

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/audit"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/dbgen"
)

var (
	ErrNoLedger     = errors.New("tally: no such ledger in the synced books")
	ErrNoCategory   = errors.New("tally: no such category")
	ErrYearsMissing = errors.New("tally: earlier financial years are not synced")
)

// Status is the company's Tally link and its recent syncs.
type Status struct {
	Link   *Link      `json:"link"` // nil before the first link
	Syncs  []SyncInfo `json:"syncs"`
	Synced []string   `json:"synced"` // financial years with a full sync
	Years  []string   `json:"years"`  // from the year the books start to the current one
	Today  string     `json:"today"`  // the server's date, YYYY-MM-DD
}

// SyncInfo is a recorded sync.
type SyncInfo struct {
	ID         int64     `json:"id"`
	FY         string    `json:"fy"`
	Kind       string    `json:"kind"`
	Status     string    `json:"status"`
	Error      string    `json:"error"`
	Added      int32     `json:"added"`
	Changed    int32     `json:"changed"`
	Deleted    int32     `json:"deleted"`
	StartedBy  string    `json:"startedBy"` // "" for a scheduled sync
	FinishedAt time.Time `json:"finishedAt"`
}

// Status returns the link and the last ten syncs.
func (s *Service) Status(ctx context.Context, u auth.User, companyID int64) (Status, error) {
	if err := s.checkCompany(ctx, u, companyID); err != nil {
		return Status{}, err
	}
	q := dbgen.New(s.pool)
	now := time.Now()
	st := Status{Syncs: []SyncInfo{}, Synced: []string{}, Years: []string{}, Today: now.Format(time.DateOnly)}
	link, err := q.TallyLink(ctx, dbgen.TallyLinkParams{CompanyID: companyID, FirmID: u.FirmID})
	if err == nil {
		st.Link = &Link{TallyName: link.TallyName, BooksFrom: link.BooksFrom.Time}
		for y := FYOf(link.BooksFrom.Time); !y.Start.After(FYOf(now).Start); y = (FY{Start: y.End()}) {
			st.Years = append(st.Years, y.String())
		}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return Status{}, err
	}
	rows, err := q.RecentSyncs(ctx, dbgen.RecentSyncsParams{CompanyID: companyID, FirmID: u.FirmID})
	if err != nil {
		return Status{}, err
	}
	for _, r := range rows {
		st.Syncs = append(st.Syncs, SyncInfo{ID: r.ID, FY: r.Fy, Kind: r.Kind, Status: r.Status, Error: r.Error,
			Added: r.Added, Changed: r.Changed, Deleted: r.Deleted, StartedBy: r.StartedByName, FinishedAt: r.FinishedAt.Time})
	}
	years, err := q.SyncedYears(ctx, companyID)
	if err != nil {
		return Status{}, err
	}
	st.Synced = append(st.Synced, years...)
	return st, nil
}

// TrialBalance is the ledgers' balances month by month for a financial year. Amounts are
// paise, debit negative. Stock is not included: Tally values it outside the vouchers.
type TrialBalance struct {
	FY      string   `json:"fy"`
	Months  []string `json:"months"` // "2026-04" ... "2027-03"
	Ledgers []TBRow  `json:"ledgers"`
}

// TBRow is one ledger. Months[i] is the month Months[i] of the trial balance.
type TBRow struct {
	Ledger       string    `json:"ledger"`
	Group        string    `json:"group"`
	PrimaryGroup string    `json:"primaryGroup"`
	Revenue      bool      `json:"revenue"` // in a group Tally marks as revenue (profit and loss)
	Opening      int64     `json:"opening"` // at the start of the year
	Months       []TBMonth `json:"months"`
}

// TBMonth is a ledger's movement in one month and its balance at the month's end.
type TBMonth struct {
	Debit   int64 `json:"debit"` // negative or zero
	Credit  int64 `json:"credit"`
	Closing int64 `json:"closing"`
}

// profitAndLoss is Tally's reserved ledger that revenue balances close into each year.
const profitAndLoss = "Profit & Loss A/c"

// TrialBalance works the trial balance out from the stored books: each ledger's opening
// balance in Tally, then every voucher that counts. Every year from the start of the books to
// the one asked for must have had a full sync. "needs CA check": at each year's end, revenue
// ledgers (Tally's groups marked as revenue) close into the Profit & Loss A/c.
func (s *Service) TrialBalance(ctx context.Context, u auth.User, companyID int64, fyText string) (TrialBalance, error) {
	if err := s.checkCompany(ctx, u, companyID); err != nil {
		return TrialBalance{}, err
	}
	return TrialBalanceOf(ctx, dbgen.New(s.pool), u.FirmID, companyID, fyText)
}

// TrialBalanceOf is TrialBalance for a company already checked to be the firm's.
func TrialBalanceOf(ctx context.Context, q *dbgen.Queries, firmID, companyID int64, fyText string) (TrialBalance, error) {
	fy, err := ParseFY(fyText)
	if err != nil {
		return TrialBalance{}, err
	}
	link, err := q.TallyLink(ctx, dbgen.TallyLinkParams{CompanyID: companyID, FirmID: firmID})
	if errors.Is(err, pgx.ErrNoRows) {
		return TrialBalance{}, ErrNotLinked
	}
	if err != nil {
		return TrialBalance{}, err
	}
	if err := checkYears(ctx, q, companyID, FYOf(link.BooksFrom.Time), fy); err != nil {
		return TrialBalance{}, err
	}
	ledgers, err := q.BookLedgers(ctx, companyID)
	if err != nil {
		return TrialBalance{}, err
	}
	moves, err := q.LedgerMovements(ctx, dbgen.LedgerMovementsParams{CompanyID: companyID, Before: pgDate(fy.End())})
	if err != nil {
		return TrialBalance{}, err
	}

	tb := TrialBalance{FY: fy.String()}
	month := map[string]int{}
	for i := 0; i < 12; i++ {
		m := fy.Start.AddDate(0, i, 0).Format("2006-01")
		month[m] = i
		tb.Months = append(tb.Months, m)
	}
	rows := map[string]*TBRow{}
	revenue := map[string]bool{}
	for _, l := range ledgers {
		rows[l.Name] = &TBRow{Ledger: l.Name, Group: l.Parent, PrimaryGroup: l.PrimaryGroup, Revenue: l.IsRevenue,
			Opening: l.OpeningPaise, Months: make([]TBMonth, 12)}
		revenue[l.Name] = l.IsRevenue
	}
	row := func(name string) *TBRow {
		if rows[name] == nil { // a ledger that is no longer in Tally under this name
			rows[name] = &TBRow{Ledger: name, Months: make([]TBMonth, 12)}
		}
		return rows[name]
	}
	for _, m := range moves {
		r := row(m.LedgerName)
		if m.Month.Time.Before(fy.Start) {
			net := m.DebitPaise + m.CreditPaise
			if revenue[m.LedgerName] {
				row(profitAndLoss).Opening += net
			} else {
				r.Opening += net
			}
			continue
		}
		i := month[m.Month.Time.Format("2006-01")]
		r.Months[i].Debit += m.DebitPaise
		r.Months[i].Credit += m.CreditPaise
	}
	for _, r := range rows {
		bal := r.Opening
		for i := range r.Months {
			bal += r.Months[i].Debit + r.Months[i].Credit
			r.Months[i].Closing = bal
		}
		tb.Ledgers = append(tb.Ledgers, *r)
	}
	sort.Slice(tb.Ledgers, func(i, j int) bool { return tb.Ledgers[i].Ledger < tb.Ledgers[j].Ledger })
	return tb, nil
}

// checkYears returns ErrYearsMissing unless every year from first to fy had a full sync.
func checkYears(ctx context.Context, q *dbgen.Queries, companyID int64, first, fy FY) error {
	synced, err := q.SyncedYears(ctx, companyID)
	if err != nil {
		return err
	}
	have := map[string]bool{}
	for _, y := range synced {
		have[y] = true
	}
	var missing []string
	for y := first; !y.Start.After(fy.Start); y = (FY{Start: y.End()}) {
		if !have[y.String()] {
			missing = append(missing, y.String())
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("%w: run a full sync of %s", ErrYearsMissing, strings.Join(missing, ", "))
	}
	return nil
}

// OpenBill is a bill still outstanding, from the bill references on the vouchers.
type OpenBill struct {
	Party     string     `json:"party"`
	Name      string     `json:"name"` // "" for amounts on account
	Type      string     `json:"type"` // New Ref, Advance or On Account
	Date      time.Time  `json:"date"`
	Due       *time.Time `json:"due"`    // nil when Tally has no credit period
	Amount    int64      `json:"amount"` // debit negative: receivable; credit positive: payable
	DaysLate  int        `json:"daysLate"`
	Reference string     `json:"reference"` // the voucher that opened it, e.g. "Sales 4"
}

var creditDays = regexp.MustCompile(`^(\d+) Days?$`)

// Bills lists the bills outstanding at the end of the day before asOf. Bills from before the
// books start in Tally (a ledger's opening bills) are not read yet.
func (s *Service) Bills(ctx context.Context, u auth.User, companyID int64, asOf time.Time) ([]OpenBill, error) {
	if err := s.checkCompany(ctx, u, companyID); err != nil {
		return nil, err
	}
	refs, err := dbgen.New(s.pool).BillRefsBefore(ctx, dbgen.BillRefsBeforeParams{CompanyID: companyID, Before: pgDate(asOf)})
	if err != nil {
		return nil, err
	}
	type key struct{ party, name string }
	var order []key
	bills := map[key]*OpenBill{}
	for _, r := range refs {
		k := key{r.LedgerName, r.BillName}
		if r.BillType == "On Account" {
			k.name = "\x00on account" // one balance per party
		}
		b := bills[k]
		if b == nil {
			b = &OpenBill{Party: r.LedgerName, Name: r.BillName, Type: r.BillType, Date: r.VoucherDate.Time,
				Reference: r.VoucherType + " " + r.VoucherNumber}
			if r.BillType == "On Account" {
				b.Name = ""
			}
			bills[k] = b
			order = append(order, k)
		}
		if r.BillType == "New Ref" && b.Type != "New Ref" { // the bill itself, after an earlier advance
			b.Type, b.Date, b.Reference = "New Ref", r.VoucherDate.Time, r.VoucherType+" "+r.VoucherNumber
		}
		if m := creditDays.FindStringSubmatch(r.CreditPeriod); m != nil && r.BillType == "New Ref" {
			n, _ := strconv.Atoi(m[1])
			due := r.VoucherDate.Time.AddDate(0, 0, n)
			b.Due = &due
		}
		b.Amount += r.AmountPaise
	}
	out := []OpenBill{}
	last := asOf.AddDate(0, 0, -1)
	for _, k := range order {
		b := bills[k]
		if b.Amount == 0 {
			continue
		}
		if b.Due != nil && last.After(*b.Due) {
			b.DaysLate = int(last.Sub(*b.Due).Hours() / 24)
		}
		out = append(out, *b)
	}
	return out, nil
}

// LedgerCategory is a ledger's standard category (plan 2.1).
type LedgerCategory struct {
	GUID     string `json:"guid"`
	Name     string `json:"name"`
	Group    string `json:"group"`
	Category string `json:"category"` // "" when no rule matches and nobody has chosen one
	Source   string `json:"source"`   // "person", "rule" or ""
	ChosenBy string `json:"chosenBy"`
	// Suggested is the language model's suggestion for a ledger with no category: a hint only.
	Suggested string `json:"suggested"`
}

// CategoryOption is a category a person can choose.
type CategoryOption struct {
	Code  string `json:"code"`
	Label string `json:"label"`
}

// Ledgers lists the company's ledgers with their categories, and the categories to choose from.
func (s *Service) Ledgers(ctx context.Context, u auth.User, companyID int64) ([]LedgerCategory, []CategoryOption, error) {
	if err := s.checkCompany(ctx, u, companyID); err != nil {
		return nil, nil, err
	}
	q := dbgen.New(s.pool)
	rows, err := q.LedgerCategoryList(ctx, companyID)
	if err != nil {
		return nil, nil, err
	}
	sugg, err := q.CategorySuggestions(ctx, companyID)
	if err != nil {
		return nil, nil, err
	}
	suggested := map[string]string{}
	for _, s := range sugg {
		suggested[s.LedgerGuid] = s.Category
	}
	out := make([]LedgerCategory, 0, len(rows))
	for _, r := range rows {
		c := LedgerCategory{GUID: r.Guid, Name: r.Name, Group: r.Parent}
		switch {
		case r.Chosen != "":
			c.Category, c.Source, c.ChosenBy = r.Chosen, "person", r.ChosenBy
		case r.ByRule != "":
			c.Category, c.Source = r.ByRule, "rule"
		default:
			c.Suggested = suggested[r.Guid]
		}
		out = append(out, c)
	}
	opts, err := q.LedgerCategoryOptions(ctx)
	if err != nil {
		return nil, nil, err
	}
	options := make([]CategoryOption, len(opts))
	for i, o := range opts {
		options[i] = CategoryOption{Code: o.Code, Label: o.Label}
	}
	return out, options, nil
}

// SetCategory records a person's category for a ledger; it then takes precedence over the rules.
func (s *Service) SetCategory(ctx context.Context, u auth.User, companyID int64, guid, category string) error {
	if err := s.checkCompany(ctx, u, companyID); err != nil {
		return err
	}
	q := dbgen.New(s.pool)
	ok, err := q.CurrentLedgerExists(ctx, dbgen.CurrentLedgerExistsParams{CompanyID: companyID, Guid: guid})
	if err != nil {
		return err
	}
	if !ok {
		return ErrNoLedger
	}
	opts, err := q.LedgerCategoryOptions(ctx)
	if err != nil {
		return err
	}
	known := false
	for _, o := range opts {
		known = known || o.Code == category
	}
	if !known {
		return ErrNoCategory
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		var old any
		if prev, err := q.LedgerCategoryChoice(ctx, dbgen.LedgerCategoryChoiceParams{CompanyID: companyID, LedgerGuid: guid}); err == nil {
			old = map[string]any{"category": prev}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err := q.SetLedgerCategory(ctx, dbgen.SetLedgerCategoryParams{CompanyID: companyID, FirmID: u.FirmID,
			LedgerGuid: guid, Category: category, ConfirmedBy: u.ID}); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{FirmID: u.FirmID, UserID: u.ID, Entity: "ledger_category",
			EntityID: strconv.FormatInt(companyID, 10) + "/" + guid, Action: "set", Old: old,
			New: map[string]any{"category": category}})
	})
}
