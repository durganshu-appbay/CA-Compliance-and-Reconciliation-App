package recon

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/companies"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/forms/gstr1"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/audit"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/dbgen"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/money"
)

var (
	ErrInvalidFile      = errors.New("recon: the file is not a valid GSTR-1 JSON")
	ErrGSTINNotCompanys = errors.New("recon: the GSTIN is not one of this company's")
	ErrBadPeriod        = errors.New("recon: the period must be YYYY-MM")
	ErrNoFiledReturn    = errors.New("recon: no filed GSTR-1 has been uploaded for this GSTIN and month")
	ErrNoPull           = errors.New("recon: no Tally pull covers this month; pull from Tally first")
	ErrNoRun            = errors.New("recon: no reconciliation has been run for this company")
)

// Service stores filed returns, runs reconciliations and reads their findings.
type Service struct{ pool *pgxpool.Pool }

func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

// FiledReturn is an uploaded return.
type FiledReturn struct {
	ID     int64  `json:"id"`
	GSTIN  string `json:"gstin"`
	Period string `json:"period"`
}

// UploadFiled stores a GSTR-1 JSON downloaded from the GST portal. Its GSTIN must be the company's.
func (s *Service) UploadFiled(ctx context.Context, u auth.User, companyID int64, data []byte) (FiledReturn, error) {
	if err := s.checkCompany(ctx, u, companyID); err != nil {
		return FiledReturn{}, err
	}
	r, err := gstr1.ParseFiled(data)
	if err != nil {
		return FiledReturn{}, fmt.Errorf("%w: %v", ErrInvalidFile, err)
	}
	if err := s.checkGSTIN(ctx, u, companyID, r.GSTIN); err != nil {
		return FiledReturn{}, err
	}
	sum := sha256.Sum256(data)
	var fr FiledReturn
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		id, err := dbgen.New(tx).CreateFiledReturn(ctx, dbgen.CreateFiledReturnParams{
			FirmID: u.FirmID, CompanyID: companyID, Gstin: r.GSTIN, Period: r.Period,
			FileSha256: sum[:], Raw: data, UploadedBy: u.ID,
		})
		if err != nil {
			return err
		}
		fr = FiledReturn{ID: id, GSTIN: r.GSTIN, Period: r.Period}
		return audit.Record(ctx, tx, audit.Entry{FirmID: u.FirmID, UserID: u.ID, Entity: "filed_return",
			EntityID: strconv.FormatInt(id, 10), Action: "upload", New: map[string]any{
				"companyId": companyID, "form": "GSTR-1", "gstin": r.GSTIN, "period": r.Period,
				"sha256": hex.EncodeToString(sum[:]),
			}})
	})
	if err != nil {
		return FiledReturn{}, fmt.Errorf("upload filed return: %w", err)
	}
	return fr, nil
}

// RunResult says what a run found.
type RunResult struct {
	RunID       int64 `json:"runId"`
	Differences int   `json:"differences"`
	Notes       int   `json:"notes"`
}

// Run reconciles the books (the latest Tally pull covering the month) against the latest
// uploaded GSTR-1 for the GSTIN and month, and stores the findings.
// [ASSUMPTION] one Tally company holds the books of one GSTIN, so all pulled vouchers count.
func (s *Service) Run(ctx context.Context, u auth.User, companyID int64, gstin, period string) (RunResult, error) {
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

	filedRow, err := q.LatestFiledReturn(ctx, dbgen.LatestFiledReturnParams{CompanyID: companyID, Gstin: gstin, Period: period})
	if errors.Is(err, pgx.ErrNoRows) {
		return RunResult{}, ErrNoFiledReturn
	}
	if err != nil {
		return RunResult{}, err
	}
	pullID, err := q.LatestPullCovering(ctx, dbgen.LatestPullCoveringParams{
		CompanyID: companyID, PeriodStart: pgDate(start), PeriodEnd: pgDate(end)})
	if errors.Is(err, pgx.ErrNoRows) {
		return RunResult{}, ErrNoPull
	}
	if err != nil {
		return RunResult{}, err
	}

	rows, err := q.VoucherLinesInPeriod(ctx, dbgen.VoucherLinesInPeriodParams{
		PullID: pullID, PeriodStart: pgDate(start), PeriodEnd: pgDate(end)})
	if err != nil {
		return RunResult{}, err
	}
	var vouchers []gstr1.BookVoucher
	var lastID int64
	for _, r := range rows {
		if r.VoucherID != lastID {
			vouchers = append(vouchers, gstr1.BookVoucher{Number: r.VoucherNumber, Date: r.VoucherDate.Time,
				PartyGSTIN: r.PartyGstin, POS: r.PlaceOfSupply})
			lastID = r.VoucherID
		}
		v := &vouchers[len(vouchers)-1]
		v.Lines = append(v.Lines, gstr1.BookLine{Kind: r.Kind, RateBP: int64(r.RateBp), Amount: money.Paise(r.AmountPaise)})
	}

	filed, err := gstr1.ParseFiled(filedRow.Raw)
	if err != nil {
		return RunResult{}, fmt.Errorf("%w: %v", ErrInvalidFile, err)
	}
	findings := Compare(gstr1.FromBooks(vouchers), filed)

	var res RunResult
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		run, err := q.CreateReconRun(ctx, dbgen.CreateReconRunParams{FirmID: u.FirmID, CompanyID: companyID,
			Gstin: gstin, Period: period, PullID: pullID, FiledReturnID: filedRow.ID, RanBy: u.ID})
		if err != nil {
			return err
		}
		res.RunID = run.ID
		for _, f := range findings {
			if f.Kind == KindNote {
				res.Notes++
			} else {
				res.Differences++
			}
			if err := q.CreateFinding(ctx, dbgen.CreateFindingParams{FirmID: u.FirmID, RunID: run.ID, Kind: f.Kind,
				Field: f.Field, MatchKey: f.Key, BooksPaise: pgInt(f.Books), FiledPaise: pgInt(f.Filed),
				BooksSource: f.BooksSource, FiledSource: f.FiledSource, Message: f.Message}); err != nil {
				return err
			}
		}
		return audit.Record(ctx, tx, audit.Entry{FirmID: u.FirmID, UserID: u.ID, Entity: "recon_run",
			EntityID: strconv.FormatInt(run.ID, 10), Action: "run", New: map[string]any{
				"companyId": companyID, "gstin": gstin, "period": period, "pullId": pullID,
				"filedReturnId": filedRow.ID, "differences": res.Differences, "notes": res.Notes,
			}})
	})
	if err != nil {
		return RunResult{}, fmt.Errorf("reconcile: %w", err)
	}
	return res, nil
}

// Run is a stored reconciliation run.
type Run struct {
	ID     int64     `json:"id"`
	GSTIN  string    `json:"gstin"`
	Period string    `json:"period"`
	RanAt  time.Time `json:"ranAt"`
	RanBy  string    `json:"ranBy"`
}

// StoredFinding is a finding as stored, for the review screen. Amounts are whole paise.
type StoredFinding struct {
	ID          int64  `json:"id"`
	Kind        string `json:"kind"`
	Field       string `json:"field"`
	Key         string `json:"key"`
	BooksPaise  *int64 `json:"booksPaise"`
	FiledPaise  *int64 `json:"filedPaise"`
	BooksSource string `json:"booksSource"`
	FiledSource string `json:"filedSource"`
	Message     string `json:"message"`
}

// RunWithFindings is a run and everything it found.
type RunWithFindings struct {
	Run
	Findings []StoredFinding `json:"findings"`
}

// Latest returns the company's most recent run with its findings, or ErrNoRun.
func (s *Service) Latest(ctx context.Context, u auth.User, companyID int64) (RunWithFindings, error) {
	if err := s.checkCompany(ctx, u, companyID); err != nil {
		return RunWithFindings{}, err
	}
	q := dbgen.New(s.pool)
	r, err := q.LatestRun(ctx, dbgen.LatestRunParams{CompanyID: companyID, FirmID: u.FirmID})
	if errors.Is(err, pgx.ErrNoRows) {
		return RunWithFindings{}, ErrNoRun
	}
	if err != nil {
		return RunWithFindings{}, err
	}
	rows, err := q.RunFindings(ctx, r.ID)
	if err != nil {
		return RunWithFindings{}, err
	}
	out := RunWithFindings{Run: Run{ID: r.ID, GSTIN: r.Gstin, Period: r.Period, RanAt: r.RanAt.Time, RanBy: r.RanByName},
		Findings: make([]StoredFinding, len(rows))}
	for i, f := range rows {
		out.Findings[i] = StoredFinding{ID: f.ID, Kind: f.Kind, Field: f.Field, Key: f.MatchKey,
			BooksPaise: fromPgInt(f.BooksPaise), FiledPaise: fromPgInt(f.FiledPaise),
			BooksSource: f.BooksSource, FiledSource: f.FiledSource, Message: f.Message}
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

func pgDate(t time.Time) pgtype.Date { return pgtype.Date{Time: t, Valid: true} }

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
