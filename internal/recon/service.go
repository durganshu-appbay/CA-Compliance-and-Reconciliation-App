package recon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/annual"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/books"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/companies"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/compliance"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/forms"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/forms/gstr1"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/forms/prepare"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/liability"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/audit"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/dbgen"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/money"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tally"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tds"
)

var (
	ErrGSTINNotCompanys = errors.New("recon: the GSTIN is not one of this company's")
	ErrBadPeriod        = errors.New("recon: the period must be YYYY-MM")
	ErrBadPair          = errors.New("recon: unknown reconciliation")
	ErrNoFiledReturn    = errors.New("recon: no filed GSTR-1 has been uploaded for this GSTIN and month")
	ErrNoGSTR2B         = errors.New("recon: no GSTR-2B has been uploaded for this GSTIN and month")
	ErrNoFiledGSTR3B    = errors.New("recon: no filed GSTR-3B has been uploaded for this GSTIN and month")
	ErrGSTR3BNotChecked = errors.New("recon: check the figures read from the filed GSTR-3B first (Portal data tab)")
	ErrNoPrepared       = errors.New("recon: the form has not been prepared for this GSTIN and month; prepare it on the Returns tab")
	ErrNoBooks          = errors.New("recon: this month's financial year has not been synced from Tally; sync it on the Books tab first")
	ErrNoRun            = errors.New("recon: no reconciliation has been run for this company")
	ErrNoForm168        = errors.New("recon: no Form 26AS or Form 168 has been uploaded for this financial year")
	ErrNoITR            = errors.New("recon: no ITR-6 JSON has been uploaded for this financial year")
)

// Pairs that can be reconciled, and the form each one checks.
var Pairs = map[string]string{
	"gstr1":           "GSTR1",     // the books' sales against the filed GSTR-1
	"gstr2b":          "GSTR2B",    // the books' purchases against GSTR-2B
	"gstr3b":          "GSTR3B",    // the prepared GSTR-3B against the filed GSTR-3B
	"prepared_gstr1":  "GSTR1",     // the prepared GSTR-1 against the books now
	"prepared_gstr3b": "GSTR3B",    // the prepared GSTR-3B against the books now
	"liability":       "LIABILITY", // tax due in the books against tax paid by the due date
	"tds_rates":       "TDS_RATES", // each TDS deduction against the section's rate
	"form168":         "FORM168",   // TDS customers deducted in the books against Form 168 Part I
	"itr6":            "ITR6",      // the filed ITR-6 against the trial balance of the year
}

// Service runs reconciliations and reads their findings. Filed returns are uploaded on the
// Documents tab and read by package portal.
type Service struct{ pool *pgxpool.Pool }

func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

// RunResult says what a run found, compared with the earlier runs of the same pair.
type RunResult struct {
	RunID       int64 `json:"runId"`
	Differences int   `json:"differences"`
	Notes       int   `json:"notes"`
	New         int   `json:"new"`
	Open        int   `json:"open"`
	Reopened    int   `json:"reopened"`
	Closed      int   `json:"closed"`
}

// ClosedFinding is a finding of the previous run that this run no longer finds.
type ClosedFinding struct {
	Kind    string `json:"kind"`
	Field   string `json:"field"`
	Key     string `json:"key"`
	Message string `json:"message"`
}

// refs are what a run read, kept on the run.
type refs struct {
	syncID, filedReturn, portalRead, preparedForm int64
}

// Run reconciles one pair for a GSTIN and "YYYY-MM" month and stores the findings.
// [ASSUMPTION] one Tally company holds the books of one GSTIN, so all synced vouchers count.
func (s *Service) Run(ctx context.Context, u auth.User, companyID int64, pair, gstin, period string) (RunResult, error) {
	form, ok := Pairs[pair]
	if !ok {
		return RunResult{}, ErrBadPair
	}
	if err := s.checkCompany(ctx, u, companyID); err != nil {
		return RunResult{}, err
	}
	if err := s.checkGSTIN(ctx, u, companyID, gstin); err != nil {
		return RunResult{}, err
	}
	start, err := time.Parse("2006-01", period)
	if err != nil {
		return RunResult{}, ErrBadPeriod
	}
	end := start.AddDate(0, 1, -1)
	q := dbgen.New(s.pool)
	var r refs
	r.syncID, err = q.LatestSyncOfYear(ctx, dbgen.LatestSyncOfYearParams{CompanyID: companyID, Fy: tally.FYOf(start).String()})
	if errors.Is(err, pgx.ErrNoRows) {
		return RunResult{}, ErrNoBooks
	}
	if err != nil {
		return RunResult{}, err
	}

	var findings []Finding
	switch pair {
	case "gstr1":
		findings, err = s.gstr1(ctx, q, companyID, gstin, period, start, end, &r)
	case "gstr2b":
		findings, err = s.gstr2b(ctx, q, companyID, gstin, period, start, end, &r)
	case "gstr3b":
		findings, err = s.gstr3b(ctx, q, companyID, gstin, period, &r)
	case "liability":
		findings, err = shortfalls(ctx, q, u.FirmID, companyID, start)
	case "tds_rates":
		findings, err = fromTDS(tds.RateIssues(ctx, q, u.FirmID, companyID, start))
	case "form168":
		findings, err = fromTDS(tds.Form168Issues(ctx, q, companyID, tally.FYOf(start).String(), similarity(ctx, q)))
	case "itr6":
		findings, err = fromAnnual(annual.ITRIssues(ctx, q, u.FirmID, companyID, tally.FYOf(start).String()))
	default:
		findings, err = s.prepared(ctx, q, u.FirmID, companyID, form, gstin, period, &r)
	}
	if err != nil {
		return RunResult{}, err
	}
	return s.store(ctx, u, companyID, pair, form, gstin, period, r, findings)
}

func (s *Service) gstr1(ctx context.Context, q *dbgen.Queries, companyID int64, gstin, period string, start, end time.Time, r *refs) ([]Finding, error) {
	filedRow, err := q.LatestFiledReturn(ctx, dbgen.LatestFiledReturnParams{CompanyID: companyID, Gstin: gstin, Period: period})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNoFiledReturn
	}
	if err != nil {
		return nil, err
	}
	r.filedReturn = filedRow.ID
	all, err := books.Load(ctx, q, companyID, start, end)
	if err != nil {
		return nil, err
	}
	filed, err := gstr1.ParseFiled(filedRow.Raw)
	if err != nil {
		return nil, fmt.Errorf("read the stored filed return: %w", err)
	}
	return Compare(gstr1.FromBooks(gstr1.Sales(all)), filed), nil
}

func (s *Service) gstr2b(ctx context.Context, q *dbgen.Queries, companyID int64, gstin, period string, start, end time.Time, r *refs) ([]Finding, error) {
	readID, err := q.CurrentPortalRead(ctx, dbgen.CurrentPortalReadParams{CompanyID: companyID, Kind: "gstr2b", Gstin: gstin, Period: period})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNoGSTR2B
	}
	if err != nil {
		return nil, err
	}
	r.portalRead = readID
	rows, err := q.GSTR2BDocuments(ctx, readID)
	if err != nil {
		return nil, err
	}
	var twoB []PurchaseDoc
	var other []Finding
	skipped := map[string]int{}
	for _, d := range rows {
		note := ""
		switch d.Section {
		case "b2b", "b2ba", "ecom", "ecoma":
		case "cdnr", "cdnra":
			note = d.DocType
		default: // isd, isda, impg, impgsez: not purchases in the books
			skipped[d.Section]++
			continue
		}
		if d.Part == "itcrev" {
			skipped["itcrev"]++
			continue
		}
		pd := PurchaseDoc{SupplierGSTIN: d.SupplierGstin, Number: d.Number, Note: note, Rejected: d.Part == "docRejdata",
			ITCAvailable: d.ItcAvailable, ITCReason: d.ItcReason,
			Amounts: [5]money.Paise{money.Paise(d.TaxablePaise.Int64), money.Paise(d.IgstPaise), money.Paise(d.CgstPaise),
				money.Paise(d.SgstPaise), money.Paise(d.CessPaise)},
			Source: fmt.Sprintf("GSTR-2B %s, %s %s", d.Section, d.SupplierName, d.Number)}
		if d.DocDate.Valid {
			t := d.DocDate.Time
			pd.Date = &t
		}
		twoB = append(twoB, pd)
	}
	for _, sec := range []string{"isd", "isda", "impg", "impgsez", "itcrev"} {
		if n := skipped[sec]; n > 0 {
			other = append(other, Finding{Kind: KindNote, Key: sec,
				Message: fmt.Sprintf("GSTR-2B has %s in %s, which are not matched to the books.", plural(n, "document"), sec)})
		}
	}
	all, err := books.Load(ctx, q, companyID, start, end)
	if err != nil {
		return nil, err
	}
	bookDocs, unregistered := Purchases(all)
	found, err := ComparePurchases(bookDocs, unregistered, twoB, similarity(ctx, q))
	if err != nil {
		return nil, err
	}
	return append(found, other...), nil
}

func (s *Service) gstr3b(ctx context.Context, q *dbgen.Queries, companyID int64, gstin, period string, r *refs) ([]Finding, error) {
	formID, err := q.CurrentPreparedForm(ctx, dbgen.CurrentPreparedFormParams{CompanyID: companyID, Form: "GSTR3B", Gstin: gstin, Period: period})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNoPrepared
	}
	if err != nil {
		return nil, err
	}
	// The newest current filed GSTR-3B of the GSTIN, and the person's newest check of its figures:
	// only checked figures are used. A read whose layout was not recognised has no GSTIN until
	// its check says which.
	reads, err := q.CurrentGSTR3BReads(ctx, dbgen.CurrentGSTR3BReadsParams{CompanyID: companyID, Period: period})
	if err != nil {
		return nil, err
	}
	var readID, checkID int64
	unchecked := false
	for _, rd := range reads {
		c, err := q.LatestGSTR3BCheck(ctx, rd.ID)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			if rd.Gstin == gstin {
				return nil, ErrGSTR3BNotChecked // the newest return of the GSTIN is not checked yet
			}
			unchecked = unchecked || rd.Gstin == ""
			continue
		case err != nil:
			return nil, err
		}
		if c.Gstin == gstin {
			readID, checkID = rd.ID, c.ID
			break
		}
	}
	switch {
	case checkID == 0 && unchecked:
		return nil, ErrGSTR3BNotChecked
	case checkID == 0:
		return nil, ErrNoFiledGSTR3B
	}
	r.preparedForm, r.portalRead = formID, readID
	prepared, _, err := storedFields(ctx, q, formID)
	if err != nil {
		return nil, err
	}
	rows, err := q.GSTR3BCheckedValues(ctx, checkID)
	if err != nil {
		return nil, err
	}
	filed := make([]FiledCell, len(rows))
	for i, c := range rows {
		filed[i] = FiledCell{Table: c.Tbl, Row: c.RowKey, Column: c.Col, Place: c.Place, Label: c.Label}
		if c.Paise.Valid {
			filed[i].Paise = forms.P(money.Paise(c.Paise.Int64))
		}
	}
	return CompareGSTR3B(prepared, filed), nil
}

func (s *Service) prepared(ctx context.Context, q *dbgen.Queries, firmID, companyID int64, form, gstin, period string, r *refs) ([]Finding, error) {
	formID, err := q.CurrentPreparedForm(ctx, dbgen.CurrentPreparedFormParams{CompanyID: companyID, Form: form, Gstin: gstin, Period: period})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNoPrepared
	}
	if err != nil {
		return nil, err
	}
	r.preparedForm = formID
	stored, byHand, err := storedFields(ctx, q, formID)
	if err != nil {
		return nil, err
	}
	now, _, _, err := prepare.Build(ctx, q, firmID, companyID, form, gstin, period)
	if err != nil {
		return nil, err
	}
	return ComparePrepared(stored, byHand, now), nil
}

// similarity scores two lists of texts pairwise with pg_trgm, in whole percent.
func similarity(ctx context.Context, q *dbgen.Queries) Similarity {
	return func(left, right []string) (map[[2]int]int, error) {
		rows, err := q.Similarities(ctx, dbgen.SimilaritiesParams{LeftTexts: left, RightTexts: right})
		if err != nil {
			return nil, err
		}
		out := map[[2]int]int{}
		for _, r := range rows {
			out[[2]int{int(r.A), int(r.B)}] = int(r.Percent)
		}
		return out, nil
	}
}

// fromTDS turns the TDS checks' issues into findings.
func fromAnnual(issues []annual.Issue, err error) ([]Finding, error) {
	if errors.Is(err, annual.ErrNoReturn) {
		return nil, ErrNoITR
	}
	if err != nil {
		return nil, err
	}
	out := make([]Finding, len(issues))
	for i, x := range issues {
		out[i] = Finding{Kind: x.Kind, Field: x.Field, Key: x.Key, Books: x.Books, Filed: x.Other,
			BooksSource: x.BooksSource, FiledSource: x.OtherSource, Message: x.Message}
	}
	return out, nil
}

func fromTDS(issues []tds.Issue, err error) ([]Finding, error) {
	if errors.Is(err, tds.ErrNoForm168) {
		return nil, ErrNoForm168
	}
	if err != nil {
		return nil, err
	}
	out := make([]Finding, len(issues))
	for i, x := range issues {
		out[i] = Finding{Kind: x.Kind, Field: x.Field, Key: x.Key, Books: x.Books, Filed: x.Other,
			BooksSource: x.BooksSource, FiledSource: x.OtherSource, Message: x.Message}
	}
	return out, nil
}

// KindShortfall is tax of the month still unpaid on its due date, carried forward.
const KindShortfall = "liability_shortfall"

// shortfalls reads the liability ledger: each tax whose month's due was not all paid by the due
// date is a finding.
func shortfalls(ctx context.Context, q *dbgen.Queries, firmID, companyID int64, month time.Time) ([]Finding, error) {
	v, err := liability.Build(ctx, q, firmID, companyID, tally.FYOf(month).String(), time.Now())
	if err != nil {
		return nil, err
	}
	key := month.Format("2006-01")
	var out []Finding
	for _, h := range v.Heads {
		for _, m := range h.Months {
			if m.Month != key || m.ShortfallAtDue == 0 {
				continue
			}
			due, paid := m.Due, m.Due-m.ShortfallAtDue
			out = append(out, Finding{Kind: KindShortfall, Field: "tax", Key: h.Tax + "|" + h.Head + "|" + key,
				Books: &due, Filed: &paid, BooksSource: "Books: " + h.Label + " due for " + key,
				FiledSource: "Payments in the books by " + m.DueDate.Format("02-01-2006"),
				Message: fmt.Sprintf("%s for %s: %s was due by %s and %s was paid by then; %s is carried forward.",
					h.Label, month.Format("January 2006"), due, m.DueDate.Format("02-01-2006"), paid, m.ShortfallAtDue)})
		}
	}
	for _, n := range v.Notes {
		out = append(out, Finding{Kind: KindNote, Key: "notes", Message: n})
	}
	return out, nil
}

// storedFields reads a prepared form's fields, and which were entered by hand.
func storedFields(ctx context.Context, q *dbgen.Queries, formID int64) ([]forms.Field, map[string]bool, error) {
	rows, err := q.PreparedFields(ctx, formID)
	if err != nil {
		return nil, nil, err
	}
	fields := make([]forms.Field, len(rows))
	byHand := map[string]bool{}
	for i, f := range rows {
		fields[i] = forms.Field{Key: f.Key, Section: f.Section, Label: f.Label, Inputs: f.Inputs}
		if f.Paise.Valid {
			fields[i].Paise = forms.P(money.Paise(f.Paise.Int64))
		}
		if f.EnteredByName != "" {
			byHand[f.Key] = true
		}
	}
	return fields, byHand, nil
}

// store saves a run: each finding's state against the earlier runs of the pair, the findings
// of the previous run that are gone (closed), and the later forms each finding affects.
func (s *Service) store(ctx context.Context, u auth.User, companyID int64, pair, form, gstin, period string, r refs, findings []Finding) (RunResult, error) {
	q := dbgen.New(s.pool)
	deps, err := q.FormDependents(ctx, form)
	if err != nil {
		return RunResult{}, err
	}
	affects := make([]string, 0, len(deps))
	for _, d := range deps {
		affects = append(affects, d.Form+": "+d.Reason)
	}
	if pair == "prepared_gstr1" || pair == "prepared_gstr3b" {
		affects = append([]string{form + ": the prepared form itself"}, affects...)
	}

	var prevRun int64
	if prev, err := q.LatestRunOfPair(ctx, dbgen.LatestRunOfPairParams{CompanyID: companyID, FirmID: u.FirmID, Pair: pair, Gstin: gstin, Period: period}); err == nil {
		prevRun = prev.ID
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return RunResult{}, err
	}
	earlier, err := q.PairFindingKeys(ctx, dbgen.PairFindingKeysParams{CompanyID: companyID, Pair: pair, Gstin: gstin, Period: period})
	if err != nil {
		return RunResult{}, err
	}
	findingKey := func(kind, field, key string) string { return kind + "\x00" + field + "\x00" + key }
	inPrev, ever := map[string]ClosedFinding{}, map[string]bool{}
	for _, e := range earlier {
		k := findingKey(e.Kind, e.Field, e.MatchKey)
		ever[k] = true
		if e.RunID == prevRun {
			inPrev[k] = ClosedFinding{Kind: e.Kind, Field: e.Field, Key: e.MatchKey, Message: e.Message}
		}
	}

	var res RunResult
	states := make([]string, len(findings))
	now := map[string]bool{}
	for i, f := range findings {
		k := findingKey(f.Kind, f.Field, f.Key)
		now[k] = true
		switch {
		case f.Kind == KindNote:
			states[i] = "note"
			res.Notes++
			continue
		case inPrev[k].Kind != "":
			states[i] = "open"
			res.Open++
		case ever[k]:
			states[i] = "reopened"
			res.Reopened++
		default:
			states[i] = "new"
			res.New++
		}
		res.Differences++
	}
	closed := []ClosedFinding{}
	for k, c := range inPrev {
		if !now[k] {
			closed = append(closed, c)
		}
	}
	res.Closed = len(closed)
	closedJSON, err := json.Marshal(closed)
	if err != nil {
		return RunResult{}, err
	}

	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		run, err := q.CreateReconRun(ctx, dbgen.CreateReconRunParams{FirmID: u.FirmID, CompanyID: companyID, Gstin: gstin,
			Period: period, SyncID: pgtype.Int8{Int64: r.syncID, Valid: true}, FiledReturnID: optional(r.filedReturn),
			RanBy: u.ID, Pair: pair, PortalRead: optional(r.portalRead), PreparedForm: optional(r.preparedForm), Closed: closedJSON})
		if err != nil {
			return err
		}
		res.RunID = run.ID
		for i, f := range findings {
			af := affects
			if f.Kind == KindNote {
				af = []string{}
			}
			if err := q.CreateFinding(ctx, dbgen.CreateFindingParams{FirmID: u.FirmID, RunID: run.ID, Kind: f.Kind,
				Field: f.Field, MatchKey: f.Key, BooksPaise: pgInt(f.Books), FiledPaise: pgInt(f.Filed),
				BooksSource: f.BooksSource, FiledSource: f.FiledSource, Message: f.Message, State: states[i], Affects: af}); err != nil {
				return err
			}
		}
		return audit.Record(ctx, tx, audit.Entry{FirmID: u.FirmID, UserID: u.ID, Entity: "recon_run",
			EntityID: strconv.FormatInt(run.ID, 10), Action: "run", New: map[string]any{
				"companyId": companyID, "pair": pair, "gstin": gstin, "period": period, "syncId": r.syncID,
				"filedReturnId": r.filedReturn, "portalRead": r.portalRead, "preparedForm": r.preparedForm,
				"differences": res.Differences, "notes": res.Notes, "closed": res.Closed,
			}})
	})
	if err != nil {
		return RunResult{}, fmt.Errorf("reconcile: %w", err)
	}
	return res, nil
}

// Run is a stored reconciliation run.
type Run struct {
	ID     int64           `json:"id"`
	Pair   string          `json:"pair"`
	GSTIN  string          `json:"gstin"`
	Period string          `json:"period"`
	RanAt  time.Time       `json:"ranAt"`
	RanBy  string          `json:"ranBy"`
	Closed []ClosedFinding `json:"closed"`
}

// StoredFinding is a finding as stored, for the review screen. Amounts are whole paise.
type StoredFinding struct {
	ID          int64    `json:"id"`
	Kind        string   `json:"kind"`
	Field       string   `json:"field"`
	Key         string   `json:"key"`
	BooksPaise  *int64   `json:"booksPaise"`
	FiledPaise  *int64   `json:"filedPaise"`
	BooksSource string   `json:"booksSource"`
	FiledSource string   `json:"filedSource"`
	Message     string   `json:"message"`
	State       string   `json:"state"`
	Affects     []string `json:"affects"`
}

// RunWithFindings is a run and everything it found.
type RunWithFindings struct {
	Run
	Findings []StoredFinding `json:"findings"`
	Recalc   []string        `json:"recalc"` // values changed since the run: run it again
}

// RunSummary is the latest run of a pair, GSTIN and month.
type RunSummary struct {
	ID          int64     `json:"id"`
	Pair        string    `json:"pair"`
	GSTIN       string    `json:"gstin"`
	Period      string    `json:"period"`
	RanAt       time.Time `json:"ranAt"`
	RanBy       string    `json:"ranBy"`
	Differences int       `json:"differences"`
}

// Latest returns the company's most recent run with its findings, or ErrNoRun. With a pair, it
// is the latest run of that pair, GSTIN and month.
func (s *Service) Latest(ctx context.Context, u auth.User, companyID int64, pair, gstin, period string) (RunWithFindings, error) {
	if err := s.checkCompany(ctx, u, companyID); err != nil {
		return RunWithFindings{}, err
	}
	q := dbgen.New(s.pool)
	var run Run
	var closed []byte
	if pair == "" {
		r, err := q.LatestRun(ctx, dbgen.LatestRunParams{CompanyID: companyID, FirmID: u.FirmID})
		if errors.Is(err, pgx.ErrNoRows) {
			return RunWithFindings{}, ErrNoRun
		}
		if err != nil {
			return RunWithFindings{}, err
		}
		run, closed = Run{ID: r.ID, Pair: r.Pair, GSTIN: r.Gstin, Period: r.Period, RanAt: r.RanAt.Time, RanBy: r.RanByName}, r.Closed
	} else {
		r, err := q.LatestRunOfPair(ctx, dbgen.LatestRunOfPairParams{CompanyID: companyID, FirmID: u.FirmID, Pair: pair, Gstin: gstin, Period: period})
		if errors.Is(err, pgx.ErrNoRows) {
			return RunWithFindings{}, ErrNoRun
		}
		if err != nil {
			return RunWithFindings{}, err
		}
		run, closed = Run{ID: r.ID, Pair: r.Pair, GSTIN: r.Gstin, Period: r.Period, RanAt: r.RanAt.Time, RanBy: r.RanByName}, r.Closed
	}
	if err := json.Unmarshal(closed, &run.Closed); err != nil {
		return RunWithFindings{}, err
	}
	rows, err := q.RunFindings(ctx, run.ID)
	if err != nil {
		return RunWithFindings{}, err
	}
	out := RunWithFindings{Run: run, Findings: make([]StoredFinding, len(rows))}
	if out.Recalc, err = compliance.RecalcReasons(ctx, q, u.FirmID, "recon_run", run.ID); err != nil {
		return RunWithFindings{}, err
	}
	for i, f := range rows {
		out.Findings[i] = StoredFinding{ID: f.ID, Kind: f.Kind, Field: f.Field, Key: f.MatchKey,
			BooksPaise: fromPgInt(f.BooksPaise), FiledPaise: fromPgInt(f.FiledPaise),
			BooksSource: f.BooksSource, FiledSource: f.FiledSource, Message: f.Message, State: f.State, Affects: f.Affects}
	}
	return out, nil
}

// Recent lists the latest run of each pair, GSTIN and month, newest first.
func (s *Service) Recent(ctx context.Context, u auth.User, companyID int64) ([]RunSummary, error) {
	if err := s.checkCompany(ctx, u, companyID); err != nil {
		return nil, err
	}
	rows, err := dbgen.New(s.pool).RecentRuns(ctx, dbgen.RecentRunsParams{CompanyID: companyID, FirmID: u.FirmID})
	if err != nil {
		return nil, err
	}
	out := make([]RunSummary, len(rows))
	for i, r := range rows {
		out[i] = RunSummary{ID: r.ID, Pair: r.Pair, GSTIN: r.Gstin, Period: r.Period, RanAt: r.RanAt.Time, RanBy: r.RanByName,
			Differences: int(r.Differences)}
	}
	return out, nil
}

func (s *Service) checkCompany(ctx context.Context, u auth.User, companyID int64) error {
	ok, err := dbgen.New(s.pool).CompanyInFirm(ctx, dbgen.CompanyInFirmParams{ID: companyID, FirmID: u.FirmID})
	if err != nil {
		return err
	}
	if !ok {
		return companies.ErrNotFound
	}
	return nil
}

func (s *Service) checkGSTIN(ctx context.Context, u auth.User, companyID int64, gstin string) error {
	ok, err := dbgen.New(s.pool).CompanyHasGSTIN(ctx, dbgen.CompanyHasGSTINParams{CompanyID: companyID, FirmID: u.FirmID, Gstin: gstin})
	if err != nil {
		return err
	}
	if !ok {
		return ErrGSTINNotCompanys
	}
	return nil
}

func optional(id int64) pgtype.Int8 { return pgtype.Int8{Int64: id, Valid: id != 0} }

func pgInt(p *money.Paise) pgtype.Int8 {
	if p == nil {
		return pgtype.Int8{}
	}
	return pgtype.Int8{Int64: int64(*p), Valid: true}
}

func fromPgInt(v pgtype.Int8) *int64 {
	if !v.Valid {
		return nil
	}
	return &v.Int64
}

// plural writes a count with its noun: "1 document", "2 documents".
func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return strconv.Itoa(n) + " " + noun + "s"
}
