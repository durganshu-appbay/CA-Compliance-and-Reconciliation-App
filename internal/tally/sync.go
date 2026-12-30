package tally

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
	"github.com/riverqueue/river"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/companies"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/audit"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/dbgen"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/llm"
)

var (
	ErrNotLinked       = errors.New("tally: no Tally company is linked to this company yet")
	ErrAlreadyLinked   = errors.New("tally: this company is already linked to a Tally company")
	ErrLinkedElsewhere = errors.New("tally: that Tally company is already linked to another company")
	ErrNotOpen         = errors.New("tally: the linked company is not open in TallyPrime")
	ErrNeedFullSync    = errors.New("tally: this financial year has not been fully synced yet; run a full sync first")
	ErrBadYear         = errors.New("tally: the financial year must look like 2026-27")
	ErrBadKind         = errors.New("tally: the sync must be full or changes")
)

// Sync kinds.
const (
	Full    = "full"
	Changes = "changes"
)

// Service links app companies to Tally companies and syncs their books.
type Service struct {
	pool   *pgxpool.Pool
	client *Client
	jobs   *river.Client[pgx.Tx] // runs the language model's suggestions; nil when none is set up
	ai     llm.Source            // each firm's model client (saved settings, else CA_LLM_*)
}

func NewService(pool *pgxpool.Pool, client *Client) *Service {
	return &Service{pool: pool, client: client}
}

// FY is an Indian financial year, April to March.
type FY struct{ Start time.Time }

// ParseFY reads "2026-27".
func ParseFY(s string) (FY, error) {
	start, end, ok := strings.Cut(s, "-")
	y, err1 := strconv.Atoi(start)
	e, err2 := strconv.Atoi(end)
	if !ok || len(start) != 4 || len(end) != 2 || err1 != nil || err2 != nil || (y+1)%100 != e {
		return FY{}, ErrBadYear
	}
	return FY{Start: time.Date(y, time.April, 1, 0, 0, 0, 0, time.UTC)}, nil
}

// FYOf is the financial year that contains d.
func FYOf(d time.Time) FY {
	y := d.Year()
	if d.Month() < time.April {
		y--
	}
	return FY{Start: time.Date(y, time.April, 1, 0, 0, 0, 0, time.UTC)}
}

func (f FY) End() time.Time { return f.Start.AddDate(1, 0, 0) }
func (f FY) String() string { return fmt.Sprintf("%d-%02d", f.Start.Year(), (f.Start.Year()+1)%100) }

// Fetched is what one sync reads from Tally.
type Fetched struct {
	Groups   []Group
	Ledgers  []Ledger
	Items    []StockItem
	Vouchers []Voucher
	IDs      []VoucherID // every voucher of the year; read by a changes sync only
}

// Fetch reads the masters and the vouchers of a financial year: all of them month by month
// when after is 0 (a full sync), otherwise those altered after it, and the list of every
// voucher of the year so that deleted ones can be found.
func Fetch(ctx context.Context, c *Client, company string, fy FY, after int64) (Fetched, error) {
	var f Fetched
	var err error
	if f.Groups, err = c.Groups(ctx, company); err != nil {
		return f, err
	}
	if f.Ledgers, err = c.Ledgers(ctx, company); err != nil {
		return f, err
	}
	if f.Items, err = c.StockItems(ctx, company); err != nil {
		return f, err
	}
	if after == 0 {
		for m := fy.Start; m.Before(fy.End()); m = m.AddDate(0, 1, 0) {
			vs, err := c.Vouchers(ctx, company, m, m.AddDate(0, 1, 0), 0)
			if err != nil {
				return f, err
			}
			f.Vouchers = append(f.Vouchers, vs...)
		}
		return f, nil
	}
	if f.Vouchers, err = c.Vouchers(ctx, company, fy.Start, fy.End(), after); err != nil {
		return f, err
	}
	f.IDs, err = c.VoucherIDs(ctx, company, fy.Start, fy.End())
	return f, err
}

// OpenCompanies lists the companies open in TallyPrime, for choosing the one to link.
func (s *Service) OpenCompanies(ctx context.Context, u auth.User, companyID int64) ([]Company, error) {
	ctx = WithFirm(ctx, u.FirmID)
	if err := s.checkCompany(ctx, u, companyID); err != nil {
		return nil, err
	}
	return s.client.Companies(ctx)
}

// Link ties the company to a Tally company, chosen by its GUID among those open in Tally.
// A company is linked once; every sync then checks that Tally has that company open.
func (s *Service) Link(ctx context.Context, u auth.User, companyID int64, guid string) (Link, error) {
	ctx = WithFirm(ctx, u.FirmID)
	if err := s.checkCompany(ctx, u, companyID); err != nil {
		return Link{}, err
	}
	q := dbgen.New(s.pool)
	if _, err := q.TallyLink(ctx, dbgen.TallyLinkParams{CompanyID: companyID, FirmID: u.FirmID}); err == nil {
		return Link{}, ErrAlreadyLinked
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return Link{}, err
	}
	elsewhere, err := q.TallyGUIDLinkedElsewhere(ctx, dbgen.TallyGUIDLinkedElsewhereParams{FirmID: u.FirmID, TallyGuid: guid, CompanyID: companyID})
	if err != nil {
		return Link{}, err
	}
	if elsewhere {
		return Link{}, ErrLinkedElsewhere
	}
	open, err := s.client.Companies(ctx)
	if err != nil {
		return Link{}, err
	}
	var tc *Company
	for i := range open {
		if open[i].GUID == guid {
			tc = &open[i]
		}
	}
	if tc == nil {
		return Link{}, ErrNotOpen
	}
	link := Link{TallyName: tc.Name, BooksFrom: tc.BooksFrom}
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := dbgen.New(tx).CreateTallyLink(ctx, dbgen.CreateTallyLinkParams{CompanyID: companyID, FirmID: u.FirmID,
			TallyGuid: guid, TallyName: tc.Name, BooksFrom: pgDate(tc.BooksFrom), LinkedBy: u.ID}); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{FirmID: u.FirmID, UserID: u.ID, Entity: "tally_link",
			EntityID: strconv.FormatInt(companyID, 10), Action: "create",
			New: map[string]any{"tallyGuid": guid, "booksFrom": tc.BooksFrom.Format(time.DateOnly)}})
	})
	if err != nil {
		return Link{}, fmt.Errorf("tally link: %w", err)
	}
	return link, nil
}

// Link is the Tally company linked to an app company.
type Link struct {
	TallyName string    `json:"tallyName"`
	BooksFrom time.Time `json:"booksFrom"`
}

// SyncResult says what a sync changed in the stored books.
type SyncResult struct {
	SyncID  int64  `json:"syncId"`
	FY      string `json:"fy"`
	Kind    string `json:"kind"`
	Added   int    `json:"added"`
	Changed int    `json:"changed"`
	Deleted int    `json:"deleted"`
}

// Sync reads the linked Tally company's books for a financial year and stores them. u.ID is 0
// for a scheduled sync. Every sync is recorded, a failed one with its error.
func (s *Service) Sync(ctx context.Context, u auth.User, companyID int64, fyText, kind string) (SyncResult, error) {
	ctx = WithFirm(ctx, u.FirmID)
	if err := s.checkCompany(ctx, u, companyID); err != nil {
		return SyncResult{}, err
	}
	fy, err := ParseFY(fyText)
	if err != nil {
		return SyncResult{}, err
	}
	if kind != Full && kind != Changes {
		return SyncResult{}, ErrBadKind
	}
	q := dbgen.New(s.pool)
	link, err := q.TallyLink(ctx, dbgen.TallyLinkParams{CompanyID: companyID, FirmID: u.FirmID})
	if errors.Is(err, pgx.ErrNoRows) {
		return SyncResult{}, ErrNotLinked
	}
	if err != nil {
		return SyncResult{}, err
	}
	var after int64
	if kind == Changes {
		after, err = q.LastSyncMark(ctx, dbgen.LastSyncMarkParams{CompanyID: companyID, Fy: fy.String()})
		if errors.Is(err, pgx.ErrNoRows) {
			return SyncResult{}, ErrNeedFullSync
		}
		if err != nil {
			return SyncResult{}, err
		}
	}
	started := time.Now()
	res, err := s.sync(ctx, u, companyID, link, fy, kind, after, started)
	if err != nil && !errors.Is(err, context.Canceled) {
		s.recordFailure(u, companyID, fy, kind, started, err)
	}
	return res, err
}

func (s *Service) sync(ctx context.Context, u auth.User, companyID int64, link dbgen.TallyLinkRow, fy FY, kind string,
	after int64, started time.Time) (SyncResult, error) {
	open, err := s.client.Companies(ctx)
	if err != nil {
		return SyncResult{}, err
	}
	var tc *Company
	for i := range open {
		if open[i].GUID == link.TallyGuid {
			tc = &open[i]
		}
	}
	if tc == nil {
		return SyncResult{}, fmt.Errorf("%w: open %q in TallyPrime and sync again", ErrNotOpen, link.TallyName)
	}
	// The mark is read before the vouchers, so a voucher altered during the sync is read again next time.
	mark := tc.VoucherMark
	f, err := Fetch(ctx, s.client, tc.Name, fy, after)
	if err != nil {
		return SyncResult{}, err
	}

	q := dbgen.New(s.pool)
	states, err := q.StateCodesByName(ctx)
	if err != nil {
		return SyncResult{}, err
	}
	stateCode := map[string]string{}
	for _, st := range states {
		stateCode[st.Name] = st.Code
	}
	stored, err := q.StoredVouchers(ctx, companyID)
	if err != nil {
		return SyncResult{}, err
	}
	have := make(map[string]dbgen.StoredVouchersRow, len(stored))
	for _, v := range stored {
		have[v.Guid] = v
	}

	// What changes: new vouchers, altered or restored ones, and stored ones Tally no longer has.
	// A full sync rewrites every voucher, because renaming a ledger in Tally does not alter the
	// vouchers that use it; only a real change keeps the old version.
	res := SyncResult{FY: fy.String(), Kind: kind}
	var write []toWrite
	for _, v := range f.Vouchers {
		old, ok := have[v.GUID]
		changed := ok && (old.Deleted || old.AlterID != v.AlterID)
		switch {
		case !ok:
			res.Added++
		case changed:
			res.Changed++
		case kind != Full:
			continue
		}
		write = append(write, toWrite{Voucher: v, keepOld: changed})
	}
	inTally := map[string]bool{}
	for _, v := range f.Vouchers {
		inTally[v.GUID] = true
	}
	for _, id := range f.IDs {
		inTally[id.GUID] = true
	}
	var gone []int64
	for _, v := range stored {
		if v.Fy == fy.String() && !v.Deleted && !inTally[v.Guid] {
			gone = append(gone, v.ID)
		}
	}
	res.Deleted = len(gone)

	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		syncID, err := q.CreateTallySync(ctx, dbgen.CreateTallySyncParams{FirmID: u.FirmID, CompanyID: companyID,
			Fy: fy.String(), Kind: kind, Status: "ok", AlterMark: mark, Added: int32(res.Added),
			Changed: int32(res.Changed), Deleted: int32(res.Deleted), StartedBy: userRef(u), StartedAt: pgTime(started)})
		if err != nil {
			return err
		}
		res.SyncID = syncID
		if tc.Name != link.TallyName || !tc.BooksFrom.Equal(link.BooksFrom.Time) {
			if err := q.UpdateTallyLink(ctx, dbgen.UpdateTallyLinkParams{CompanyID: companyID, TallyName: tc.Name,
				BooksFrom: pgDate(tc.BooksFrom)}); err != nil {
				return err
			}
		}
		if err := storeMasters(ctx, q, u.FirmID, companyID, f); err != nil {
			return err
		}
		if err := storeVouchers(ctx, q, u.FirmID, companyID, syncID, write, have, stateCode); err != nil {
			return err
		}
		for _, id := range gone {
			if err := q.SaveVoucherVersion(ctx, dbgen.SaveVoucherVersionParams{Reason: "deleted", SyncID: syncID, VoucherID: id}); err != nil {
				return err
			}
			if err := q.MarkVoucherDeleted(ctx, dbgen.MarkVoucherDeletedParams{ID: id, SyncID: syncID}); err != nil {
				return err
			}
		}
		return audit.Record(ctx, tx, audit.Entry{FirmID: u.FirmID, UserID: u.ID, Entity: "tally_sync",
			EntityID: strconv.FormatInt(syncID, 10), Action: "sync", New: map[string]any{
				"companyId": companyID, "fy": fy.String(), "kind": kind, "alterMark": mark,
				"added": res.Added, "changed": res.Changed, "deleted": res.Deleted,
			}})
	})
	if err != nil {
		return SyncResult{}, fmt.Errorf("tally sync: %w", err)
	}
	return res, nil
}

func storeMasters(ctx context.Context, q *dbgen.Queries, firmID, companyID int64, f Fetched) error {
	var present []string
	for _, g := range f.Groups {
		present = append(present, g.GUID)
		if err := q.UpsertTallyGroup(ctx, dbgen.UpsertTallyGroupParams{FirmID: firmID, CompanyID: companyID, Guid: g.GUID,
			Name: g.Name, Parent: g.Parent, PrimaryGroup: g.PrimaryGroup, IsRevenue: g.IsRevenue, AlterID: g.AlterID}); err != nil {
			return err
		}
	}
	if err := q.MarkGroupsDeleted(ctx, dbgen.MarkGroupsDeletedParams{CompanyID: companyID, Present: present}); err != nil {
		return err
	}
	var rates []dbgen.CreateGSTRatesParams
	addRates := func(guid string, rs []GSTRate) {
		for _, r := range rs {
			rates = append(rates, dbgen.CreateGSTRatesParams{FirmID: firmID, CompanyID: companyID, MasterGuid: guid,
				ApplicableFrom: pgDate(r.From), Taxability: r.Taxability, Hsn: r.HSN,
				IgstBp: int32(r.IGST), CgstBp: int32(r.CGST), SgstBp: int32(r.SGST)})
		}
	}
	present = present[:0]
	for _, l := range f.Ledgers {
		present = append(present, l.GUID)
		if err := q.UpsertTallyLedger(ctx, dbgen.UpsertTallyLedgerParams{FirmID: firmID, CompanyID: companyID, Guid: l.GUID,
			Name: l.Name, Parent: l.Parent, PrimaryGroup: l.PrimaryGroup, OpeningPaise: int64(l.Opening), Pan: l.PAN,
			Gstin: l.GSTIN, GstRegType: l.GSTRegType, State: l.State, TaxType: l.TaxType, GstDutyHead: l.DutyHead,
			BillWise: l.BillWise, AlterID: l.AlterID}); err != nil {
			return err
		}
		addRates(l.GUID, l.GSTRates)
	}
	if err := q.MarkLedgersDeleted(ctx, dbgen.MarkLedgersDeletedParams{CompanyID: companyID, Present: present}); err != nil {
		return err
	}
	present = present[:0]
	for _, it := range f.Items {
		present = append(present, it.GUID)
		if err := q.UpsertTallyStockItem(ctx, dbgen.UpsertTallyStockItemParams{FirmID: firmID, CompanyID: companyID,
			Guid: it.GUID, Name: it.Name, Parent: it.Parent, Unit: it.Unit, AlterID: it.AlterID}); err != nil {
			return err
		}
		addRates(it.GUID, it.GSTRates)
	}
	if err := q.MarkStockItemsDeleted(ctx, dbgen.MarkStockItemsDeletedParams{CompanyID: companyID, Present: present}); err != nil {
		return err
	}
	if err := q.DeleteGSTRates(ctx, companyID); err != nil {
		return err
	}
	_, err := q.CreateGSTRates(ctx, rates)
	return err
}

// toWrite is a voucher to store; keepOld says its stored version changed and is kept.
type toWrite struct {
	Voucher
	keepOld bool
}

func storeVouchers(ctx context.Context, q *dbgen.Queries, firmID, companyID, syncID int64, write []toWrite,
	have map[string]dbgen.StoredVouchersRow, stateCode map[string]string) error {
	var lines []dbgen.CreateBookLinesParams
	var bills []dbgen.CreateBookBillRefsParams
	var items []dbgen.CreateBookItemsParams
	for _, v := range write {
		if old, ok := have[v.GUID]; ok {
			if v.keepOld {
				if err := q.SaveVoucherVersion(ctx, dbgen.SaveVoucherVersionParams{Reason: "changed", SyncID: syncID, VoucherID: old.ID}); err != nil {
					return err
				}
			}
			if err := q.DeleteVoucherChildren(ctx, old.ID); err != nil {
				return err
			}
		}
		pos := stateCode[strings.ToLower(v.PlaceOfSupply)]
		id, err := q.UpsertBookVoucher(ctx, dbgen.UpsertBookVoucherParams{FirmID: firmID, CompanyID: companyID,
			Fy: FYOf(v.Date).String(), Guid: v.GUID, MasterID: v.MasterID, AlterID: v.AlterID, VoucherType: v.Type,
			BaseType: v.BaseType, VoucherNumber: v.Number, VoucherDate: pgDate(v.Date), Reference: v.Reference,
			ReferenceDate: pgDate(v.ReferenceDate), PartyName: v.PartyName, PartyGstin: strings.ToUpper(v.PartyGSTIN),
			PlaceOfSupply: pos, PlaceOfSupplyName: v.PlaceOfSupply, Narration: v.Narration, Cancelled: v.Cancelled,
			Optional: v.Optional, SyncID: syncID})
		if err != nil {
			return fmt.Errorf("store voucher %s: %w", v.GUID, err)
		}
		for i, l := range v.Lines {
			lines = append(lines, dbgen.CreateBookLinesParams{VoucherID: id, Position: int32(i), LedgerName: l.Ledger, AmountPaise: int64(l.Amount)})
			for _, b := range l.Bills {
				bills = append(bills, dbgen.CreateBookBillRefsParams{VoucherID: id, LinePosition: int32(i), BillName: b.Name,
					BillType: b.Type, CreditPeriod: b.CreditPeriod, AmountPaise: int64(b.Amount)})
			}
		}
		for i, it := range v.Items {
			items = append(items, dbgen.CreateBookItemsParams{VoucherID: id, Position: int32(i), ItemName: it.Item,
				Quantity: it.Quantity, Rate: it.Rate, AmountPaise: int64(it.Amount), LedgerName: it.Ledger})
		}
	}
	if _, err := q.CreateBookLines(ctx, lines); err != nil {
		return err
	}
	if _, err := q.CreateBookBillRefs(ctx, bills); err != nil {
		return err
	}
	_, err := q.CreateBookItems(ctx, items)
	return err
}

// recordFailure stores a failed sync so that it is never silent. It runs on its own context:
// the request's may be done.
func (s *Service) recordFailure(u auth.User, companyID int64, fy FY, kind string, started time.Time, cause error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	msg := strings.TrimPrefix(cause.Error(), "tally: ")
	_ = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		id, err := dbgen.New(tx).CreateTallySync(ctx, dbgen.CreateTallySyncParams{FirmID: u.FirmID, CompanyID: companyID,
			Fy: fy.String(), Kind: kind, Status: "failed", Error: msg, StartedBy: userRef(u), StartedAt: pgTime(started)})
		if err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{FirmID: u.FirmID, UserID: u.ID, Entity: "tally_sync",
			EntityID: strconv.FormatInt(id, 10), Action: "sync-failed",
			New: map[string]any{"companyId": companyID, "fy": fy.String(), "kind": kind}})
	})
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

func userRef(u auth.User) pgtype.Int8 { return pgtype.Int8{Int64: u.ID, Valid: u.ID != 0} }

func pgDate(t time.Time) pgtype.Date {
	if t.IsZero() {
		return pgtype.Date{}
	}
	return pgtype.Date{Time: t, Valid: true}
}

func pgTime(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t, Valid: true} }
