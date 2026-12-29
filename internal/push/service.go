// Package push sends entries the CA approved to Tally (plan 2.4): adjustment journals, tax
// entries and missing vouchers, on ledgers Tally already has. Every push has the safeguards of
// the plan: only the CA approves and pushes (checked here, on the server), the exact XML is shown
// before sending, the voucher carries the app's tag in its narration, every attempt is logged
// with Tally's answer, and the books are pulled again to confirm the voucher is there, after
// which the finding it corrects is reconciled again.
package push

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/companies"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/audit"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/dbgen"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/money"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/recon"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tally"
)

var (
	ErrBadRequest = errors.New("push: the entry is not complete")
	ErrCAOnly     = errors.New("push: only the CA approves and pushes entries to Tally")
	ErrNotFound   = errors.New("push: no such entry")
	ErrState      = errors.New("push: the entry is not in a state for that")
	ErrRefused    = errors.New("push: Tally did not create the voucher")
)

// VoucherTypes are the voucher types an entry may have (Tally's built-in ones).
var VoucherTypes = []string{"Journal", "Purchase", "Sales", "Payment", "Receipt", "Contra", "Debit Note", "Credit Note"}

type Service struct {
	pool  *pgxpool.Pool
	tally *tally.Service
	recon *recon.Service
}

func NewService(pool *pgxpool.Pool, t *tally.Service, r *recon.Service) *Service {
	return &Service{pool: pool, tally: t, recon: r}
}

// Line is a ledger line. Debits are negative and credits positive, as Tally signs them.
type Line struct {
	Ledger string `json:"ledger"`
	Paise  int64  `json:"paise"`
}

// Proposal is a new entry for Tally. Dates are YYYY-MM-DD.
type Proposal struct {
	FindingID     *int64 `json:"findingId"`
	Type          string `json:"type"`
	Date          string `json:"date"`
	Reference     string `json:"reference"`
	ReferenceDate string `json:"referenceDate"`
	Party         string `json:"party"`
	Narration     string `json:"narration"`
	Lines         []Line `json:"lines"`
}

// LogEntry is one attempt to push.
type LogEntry struct {
	At      time.Time `json:"at"`
	User    string    `json:"user"`
	Outcome string    `json:"outcome"` // created, refused or failed
	Reply   string    `json:"reply"`
}

// Entry is a proposed entry and what became of it.
type Entry struct {
	ID            int64      `json:"id"`
	Tag           string     `json:"tag"`
	FindingID     *int64     `json:"findingId"`
	Type          string     `json:"type"`
	Date          string     `json:"date"`
	Reference     string     `json:"reference"`
	ReferenceDate string     `json:"referenceDate"`
	Party         string     `json:"party"`
	Narration     string     `json:"narration"`
	Lines         []Line     `json:"lines"`
	Status        string     `json:"status"`
	ProposedBy    string     `json:"proposedBy"`
	ProposedAt    time.Time  `json:"proposedAt"`
	ApprovedBy    string     `json:"approvedBy"`
	ApprovedAt    *time.Time `json:"approvedAt"`
	VoucherGUID   string     `json:"voucherGuid"`
	RerunID       *int64     `json:"rerunId"`
	Log           []LogEntry `json:"log"`
}

// FindingOption is a current finding an entry may correct.
type FindingOption struct {
	ID      int64  `json:"id"`
	Pair    string `json:"pair"`
	GSTIN   string `json:"gstin"`
	Period  string `json:"period"`
	Message string `json:"message"`
}

// View is the Push tab: the entries, and what a new one can use.
type View struct {
	Entries      []Entry         `json:"entries"`
	Ledgers      []string        `json:"ledgers"`
	Findings     []FindingOption `json:"findings"`
	VoucherTypes []string        `json:"voucherTypes"`
}

// Tag is the reference a pushed voucher carries in its narration, to find and reverse it.
func Tag(id int64) string { return "CA-PUSH-" + strconv.FormatInt(id, 10) }

func (s *Service) List(ctx context.Context, u auth.User, companyID int64) (View, error) {
	if err := s.checkCompany(ctx, u, companyID); err != nil {
		return View{}, err
	}
	q := dbgen.New(s.pool)
	rows, err := q.Pushes(ctx, dbgen.PushesParams{CompanyID: companyID, FirmID: u.FirmID})
	if err != nil {
		return View{}, err
	}
	entries, err := s.entries(ctx, q, rows)
	if err != nil {
		return View{}, err
	}
	ledgers, err := q.PushLedgerNames(ctx, companyID)
	if err != nil {
		return View{}, err
	}
	frows, err := q.CurrentFindings(ctx, dbgen.CurrentFindingsParams{CompanyID: companyID, FirmID: u.FirmID})
	if err != nil {
		return View{}, err
	}
	findings := make([]FindingOption, 0, len(frows))
	for _, f := range frows {
		findings = append(findings, FindingOption{ID: f.ID, Pair: f.Pair, GSTIN: f.Gstin, Period: f.Period, Message: f.Message})
	}
	if ledgers == nil {
		ledgers = []string{}
	}
	return View{Entries: entries, Ledgers: ledgers, Findings: findings, VoucherTypes: VoucherTypes}, nil
}

func (s *Service) entries(ctx context.Context, q *dbgen.Queries, rows []dbgen.PushesRow) ([]Entry, error) {
	ids := make([]int64, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	lines, err := q.PushLines(ctx, ids)
	if err != nil {
		return nil, err
	}
	logs, err := q.PushLog(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(rows))
	for _, r := range rows {
		e := Entry{ID: r.ID, Tag: Tag(r.ID), Type: r.VoucherType, Date: r.VoucherDate.Time.Format(time.DateOnly),
			Reference: r.Reference, Party: r.PartyLedger, Narration: r.Narration, Status: r.Status,
			ProposedBy: r.ProposedBy, ProposedAt: r.ProposedAt.Time, ApprovedBy: r.ApprovedBy,
			Lines: []Line{}, Log: []LogEntry{}}
		if r.FindingID.Valid {
			e.FindingID = &r.FindingID.Int64
		}
		if r.ReferenceDate.Valid {
			e.ReferenceDate = r.ReferenceDate.Time.Format(time.DateOnly)
		}
		if r.ApprovedAt.Valid {
			e.ApprovedAt = &r.ApprovedAt.Time
		}
		if r.VoucherGuid.Valid {
			e.VoucherGUID = r.VoucherGuid.String
		}
		if r.RerunID.Valid {
			e.RerunID = &r.RerunID.Int64
		}
		for _, l := range lines {
			if l.PushID == r.ID {
				e.Lines = append(e.Lines, Line{Ledger: l.LedgerName, Paise: l.AmountPaise})
			}
		}
		for _, l := range logs {
			if l.PushID == r.ID {
				e.Log = append(e.Log, LogEntry{At: l.At.Time, User: l.UserName, Outcome: l.Outcome, Reply: l.Reply})
			}
		}
		out = append(out, e)
	}
	return out, nil
}

// Propose stores a new entry. Any role may propose; the ledgers must be ones Tally has.
func (s *Service) Propose(ctx context.Context, u auth.User, companyID int64, p Proposal) (int64, error) {
	if err := s.checkCompany(ctx, u, companyID); err != nil {
		return 0, err
	}
	q := dbgen.New(s.pool)
	date, refDate, err := checkProposal(p)
	if err != nil {
		return 0, err
	}
	for _, l := range p.Lines {
		if _, err := q.LedgerForPush(ctx, dbgen.LedgerForPushParams{CompanyID: companyID, Name: l.Ledger}); errors.Is(err, pgx.ErrNoRows) {
			return 0, fmt.Errorf("%w: Tally has no ledger %q; make it in Tally and sync first", ErrBadRequest, l.Ledger)
		} else if err != nil {
			return 0, err
		}
	}
	var finding pgtype.Int8
	if p.FindingID != nil {
		if _, err := q.FindingRun(ctx, dbgen.FindingRunParams{ID: *p.FindingID, CompanyID: companyID, FirmID: u.FirmID}); errors.Is(err, pgx.ErrNoRows) {
			return 0, fmt.Errorf("%w: no such finding", ErrBadRequest)
		} else if err != nil {
			return 0, err
		}
		finding = pgtype.Int8{Int64: *p.FindingID, Valid: true}
	}
	var id int64
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		id, err = q.CreatePush(ctx, dbgen.CreatePushParams{FirmID: u.FirmID, CompanyID: companyID, FindingID: finding,
			VoucherType: p.Type, VoucherDate: pgDate(date), Reference: strings.TrimSpace(p.Reference), ReferenceDate: pgDate(refDate),
			PartyLedger: p.Party, Narration: strings.TrimSpace(p.Narration), ProposedBy: u.ID})
		if err != nil {
			return err
		}
		for i, l := range p.Lines {
			if err := q.CreatePushLine(ctx, dbgen.CreatePushLineParams{PushID: id, Position: int32(i), LedgerName: l.Ledger, AmountPaise: l.Paise}); err != nil {
				return err
			}
		}
		return audit.Record(ctx, tx, audit.Entry{FirmID: u.FirmID, UserID: u.ID, Entity: "tally_push",
			EntityID: strconv.FormatInt(id, 10), Action: "propose", New: p})
	})
	return id, err
}

// checkProposal checks what can be checked without the database: the type, the dates, and that
// the lines balance, with the party among them.
func checkProposal(p Proposal) (date, refDate time.Time, err error) {
	bad := func(why string) (time.Time, time.Time, error) {
		return time.Time{}, time.Time{}, fmt.Errorf("%w: %s", ErrBadRequest, why)
	}
	known := false
	for _, t := range VoucherTypes {
		known = known || t == p.Type
	}
	if !known {
		return bad("choose a voucher type")
	}
	if date, err = time.Parse(time.DateOnly, p.Date); err != nil {
		return bad("the date must be a date")
	}
	if p.ReferenceDate != "" {
		if refDate, err = time.Parse(time.DateOnly, p.ReferenceDate); err != nil {
			return bad("the reference date must be a date")
		}
	}
	if len(p.Lines) < 2 {
		return bad("an entry needs at least two ledger lines")
	}
	var sum int64
	party := p.Party == ""
	for _, l := range p.Lines {
		if strings.TrimSpace(l.Ledger) == "" || l.Paise == 0 {
			return bad("every line needs a ledger and an amount")
		}
		sum += l.Paise
		party = party || l.Ledger == p.Party
	}
	if sum != 0 {
		return bad("debits and credits differ by " + money.Paise(abs(sum)).String())
	}
	if !party {
		return bad("the party ledger must be one of the lines")
	}
	return date, refDate, nil
}

func abs(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}

// Approve marks a proposed entry approved. Only the CA may.
func (s *Service) Approve(ctx context.Context, u auth.User, companyID, id int64) error {
	if u.Role != auth.RoleCA {
		return ErrCAOnly
	}
	return s.move(ctx, u, companyID, id, "proposed", "approved", "approve")
}

// Discard drops an entry not yet pushed. Anyone may drop a proposed one; an approved one only the CA.
func (s *Service) Discard(ctx context.Context, u auth.User, companyID, id int64) error {
	e, err := s.get(ctx, u, companyID, id)
	if err != nil {
		return err
	}
	if e.Status == "approved" && u.Role != auth.RoleCA {
		return ErrCAOnly
	}
	return s.move(ctx, u, companyID, id, e.Status, "discarded", "discard")
}

func (s *Service) move(ctx context.Context, u auth.User, companyID, id int64, from, to, action string) error {
	if _, err := s.get(ctx, u, companyID, id); err != nil {
		return err
	}
	if from != "proposed" && from != "approved" {
		return ErrState
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		n, err := dbgen.New(tx).SetPushStatus(ctx, dbgen.SetPushStatusParams{Status: to, FromStatus: from, ID: id,
			UserID: pgtype.Int8{Int64: u.ID, Valid: true}})
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrState
		}
		return audit.Record(ctx, tx, audit.Entry{FirmID: u.FirmID, UserID: u.ID, Entity: "tally_push",
			EntityID: strconv.FormatInt(id, 10), Action: action, Old: map[string]string{"status": from}, New: map[string]string{"status": to}})
	})
}

// Preview is the exact request a push of the entry sends to Tally.
func (s *Service) Preview(ctx context.Context, u auth.User, companyID, id int64) (string, error) {
	e, err := s.get(ctx, u, companyID, id)
	if err != nil {
		return "", err
	}
	v, err := s.voucher(ctx, companyID, e)
	if err != nil {
		return "", err
	}
	return s.tally.PushPreview(ctx, u, companyID, v)
}

// Result says what a push did.
type Result struct {
	Status        string            `json:"status"`
	Confirmed     bool              `json:"confirmed"` // the voucher was found in the books pulled again
	Sync          *tally.SyncResult `json:"sync"`
	Rerun         *recon.RunResult  `json:"rerun"`
	FindingClosed bool              `json:"findingClosed"`
}

// Push sends an approved entry to Tally, then pulls the books again to confirm it and runs the
// finding's reconciliation again. Only the CA may. An entry Tally created but the pull did not
// find yet ("pushed") is confirmed again without sending it twice.
func (s *Service) Push(ctx context.Context, u auth.User, companyID, id int64) (Result, error) {
	if u.Role != auth.RoleCA {
		return Result{}, ErrCAOnly
	}
	e, err := s.get(ctx, u, companyID, id)
	if err != nil {
		return Result{}, err
	}
	switch e.Status {
	case "approved":
		if err := s.send(ctx, u, companyID, e); err != nil {
			return Result{}, err
		}
	case "pushed":
	default:
		return Result{}, ErrState
	}
	return s.confirm(ctx, u, companyID, id)
}

// send pushes the entry, holding its row so that two pushes of it cannot both send it, and logs
// the attempt with Tally's answer whatever it was.
func (s *Service) send(ctx context.Context, u auth.User, companyID int64, e Entry) error {
	v, err := s.voucher(ctx, companyID, e)
	if err != nil {
		return err
	}
	var refused error
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		status, err := q.LockPush(ctx, dbgen.LockPushParams{ID: e.ID, CompanyID: companyID, FirmID: u.FirmID})
		if err != nil {
			return err
		}
		if status != "approved" {
			return ErrState
		}
		req, res, err := s.tally.Push(ctx, u, companyID, v)
		outcome, reply := "created", fmt.Sprintf("Created %d voucher (Tally master ID %d)", res.Created, res.LastVoucherID)
		switch {
		case err != nil:
			outcome, reply, refused = "failed", err.Error(), err
		case res.Created != 1:
			outcome, reply = "refused", strings.Join(res.LineErrors, "; ")
			if reply == "" {
				reply = fmt.Sprintf("Tally created %d vouchers and reported %d errors", res.Created, res.Errors)
			}
			refused = fmt.Errorf("%w: %s", ErrRefused, reply)
		}
		if req == "" {
			req = "(not sent)"
		}
		if err := q.LogPush(ctx, dbgen.LogPushParams{FirmID: u.FirmID, PushID: e.ID, UserID: u.ID, Request: req,
			Outcome: outcome, Reply: reply}); err != nil {
			return err
		}
		if outcome == "created" {
			if err := q.SetPushCreated(ctx, dbgen.SetPushCreatedParams{ID: e.ID, TallyMasterID: pgtype.Int8{Int64: res.LastVoucherID, Valid: true}}); err != nil {
				return err
			}
		}
		return audit.Record(ctx, tx, audit.Entry{FirmID: u.FirmID, UserID: u.ID, Entity: "tally_push",
			EntityID: strconv.FormatInt(e.ID, 10), Action: "push", New: map[string]any{"outcome": outcome, "reply": reply}})
	})
	if err != nil {
		return err
	}
	return refused
}

// confirm pulls the year's changes from Tally, looks for the pushed voucher, and runs the
// finding's reconciliation again.
func (s *Service) confirm(ctx context.Context, u auth.User, companyID, id int64) (Result, error) {
	q := dbgen.New(s.pool)
	row, err := q.Push(ctx, dbgen.PushParams{ID: id, CompanyID: companyID, FirmID: u.FirmID})
	if err != nil {
		return Result{}, err
	}
	fy := tally.FYOf(row.VoucherDate.Time).String()
	sync, err := s.tally.Sync(ctx, u, companyID, fy, tally.Changes)
	if errors.Is(err, tally.ErrNeedFullSync) {
		sync, err = s.tally.Sync(ctx, u, companyID, fy, tally.Full)
	}
	if err != nil {
		return Result{Status: "pushed"}, fmt.Errorf("push: created in Tally, but pulling the books again failed: %w", err)
	}
	res := Result{Status: "pushed", Sync: &sync}
	v, err := q.VoucherByMasterID(ctx, dbgen.VoucherByMasterIDParams{CompanyID: companyID, MasterID: row.TallyMasterID.Int64})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !strings.Contains(v.Narration, Tag(id))) {
		return res, nil // not there yet: the entry stays "pushed" and can be confirmed again
	}
	if err != nil {
		return Result{}, err
	}
	if err := q.SetPushConfirmed(ctx, dbgen.SetPushConfirmedParams{ID: id, VoucherGuid: pgtype.Text{String: v.Guid, Valid: true},
		SyncID: pgtype.Int8{Int64: sync.SyncID, Valid: true}}); err != nil {
		return Result{}, err
	}
	res.Status, res.Confirmed = "confirmed", true
	if !row.FindingID.Valid {
		return res, nil
	}
	f, err := q.FindingRun(ctx, dbgen.FindingRunParams{ID: row.FindingID.Int64, CompanyID: companyID, FirmID: u.FirmID})
	if err != nil {
		return res, err
	}
	run, err := s.recon.Run(ctx, u, companyID, f.Pair, f.Gstin, f.Period)
	if err != nil {
		return res, fmt.Errorf("push: confirmed in Tally, but reconciling again failed: %w", err)
	}
	res.Rerun = &run
	if err := q.SetPushRerun(ctx, dbgen.SetPushRerunParams{ID: id, RerunID: pgtype.Int8{Int64: run.RunID, Valid: true}}); err != nil {
		return res, err
	}
	latest, err := s.recon.Latest(ctx, u, companyID, f.Pair, f.Gstin, f.Period)
	if err != nil {
		return res, err
	}
	for _, c := range latest.Closed {
		res.FindingClosed = res.FindingClosed || (c.Kind == f.Kind && c.Field == f.Field && c.Key == f.MatchKey)
	}
	return res, nil
}

// voucher is the entry as a Tally voucher, its narration ending with the tag.
func (s *Service) voucher(ctx context.Context, companyID int64, e Entry) (tally.NewVoucher, error) {
	v := tally.NewVoucher{Type: e.Type, Reference: e.Reference, Party: e.Party,
		Narration: strings.TrimSpace(e.Narration + " [" + Tag(e.ID) + "]")}
	v.Date, _ = time.Parse(time.DateOnly, e.Date)
	if e.ReferenceDate != "" {
		v.ReferenceDate, _ = time.Parse(time.DateOnly, e.ReferenceDate)
	}
	if e.Party != "" {
		l, err := dbgen.New(s.pool).LedgerForPush(ctx, dbgen.LedgerForPushParams{CompanyID: companyID, Name: e.Party})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return v, err
		}
		v.PartyGSTIN = l.Gstin
	}
	for _, l := range e.Lines {
		v.Lines = append(v.Lines, tally.Line{Ledger: l.Ledger, Amount: money.Paise(l.Paise)})
	}
	return v, nil
}

func (s *Service) get(ctx context.Context, u auth.User, companyID, id int64) (Entry, error) {
	if err := s.checkCompany(ctx, u, companyID); err != nil {
		return Entry{}, err
	}
	q := dbgen.New(s.pool)
	row, err := q.Push(ctx, dbgen.PushParams{ID: id, CompanyID: companyID, FirmID: u.FirmID})
	if errors.Is(err, pgx.ErrNoRows) {
		return Entry{}, ErrNotFound
	}
	if err != nil {
		return Entry{}, err
	}
	entries, err := s.entries(ctx, q, []dbgen.PushesRow{dbgen.PushesRow(row)})
	if err != nil {
		return Entry{}, err
	}
	return entries[0], nil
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

func pgDate(t time.Time) pgtype.Date { return pgtype.Date{Time: t, Valid: !t.IsZero()} }
