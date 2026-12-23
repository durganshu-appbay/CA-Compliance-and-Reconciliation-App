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

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/companies"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/audit"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/dbgen"
)

// Service pulls books from Tally and stores each pull as a snapshot.
type Service struct {
	pool   *pgxpool.Pool
	client *Client
}

func NewService(pool *pgxpool.Pool, client *Client) *Service {
	return &Service{pool: pool, client: client}
}

// PullResult says what a pull stored.
type PullResult struct {
	PullID       int64 `json:"pullId"`
	VoucherCount int   `json:"voucherCount"`
}

// Pull reads ledgers and sales vouchers dated from..to and stores them for the company.
// Cancelled vouchers are not stored: they carry no amounts.
func (s *Service) Pull(ctx context.Context, u auth.User, companyID int64, from, to time.Time) (PullResult, error) {
	if to.Before(from) {
		return PullResult{}, errors.New("tally: the to-date is before the from-date")
	}
	q := dbgen.New(s.pool)
	ok, err := q.CompanyInFirm(ctx, dbgen.CompanyInFirmParams{ID: companyID, FirmID: u.FirmID})
	if err != nil {
		return PullResult{}, err
	}
	if !ok {
		return PullResult{}, companies.ErrNotFound
	}
	states, err := q.StateCodesByName(ctx)
	if err != nil {
		return PullResult{}, err
	}
	stateCode := map[string]string{}
	for _, st := range states {
		stateCode[st.Name] = st.Code
	}

	ledgers, err := s.client.Ledgers(ctx)
	if err != nil {
		return PullResult{}, err
	}
	byName := make(map[string]Ledger, len(ledgers))
	for _, l := range ledgers {
		byName[l.Name] = l
	}
	all, err := s.client.SalesVouchers(ctx, from, to)
	if err != nil {
		return PullResult{}, err
	}
	var vouchers []Voucher
	for _, v := range all {
		if !v.Cancelled {
			vouchers = append(vouchers, v)
		}
	}

	var res PullResult
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		pullID, err := q.CreateTallyPull(ctx, dbgen.CreateTallyPullParams{
			FirmID: u.FirmID, CompanyID: companyID, FromDate: pgDate(from), ToDate: pgDate(to),
			PulledBy: u.ID, VoucherCount: int32(len(vouchers)),
		})
		if err != nil {
			return err
		}
		for _, v := range vouchers {
			gstin := v.PartyGSTIN
			if gstin == "" {
				gstin = byName[v.PartyName].PartyGSTIN
			}
			pos := stateCode[strings.ToLower(v.PlaceOfSupply)]
			if pos == "" && v.PlaceOfSupply == "" && len(gstin) >= 2 {
				pos = gstin[:2]
			}
			vid, err := q.CreateVoucher(ctx, dbgen.CreateVoucherParams{
				FirmID: u.FirmID, CompanyID: companyID, Fy: financialYear(v.Date), PullID: pullID,
				TallyGuid: v.GUID, VoucherType: v.Type, VoucherNumber: v.Number, VoucherDate: pgDate(v.Date),
				PartyName: v.PartyName, PartyGstin: gstin, PlaceOfSupply: pos,
			})
			if err != nil {
				return fmt.Errorf("store voucher %q: %w", v.Number, err)
			}
			for _, l := range v.Lines {
				kind, rate := classify(l.Ledger, byName[l.Ledger], v.PartyName)
				if err := q.CreateVoucherLine(ctx, dbgen.CreateVoucherLineParams{
					VoucherID: vid, LedgerName: l.Ledger, Kind: kind, RateBp: int32(rate), AmountPaise: int64(l.Amount),
				}); err != nil {
					return err
				}
			}
		}
		res = PullResult{PullID: pullID, VoucherCount: len(vouchers)}
		return audit.Record(ctx, tx, audit.Entry{FirmID: u.FirmID, UserID: u.ID, Entity: "tally_pull",
			EntityID: strconv.FormatInt(pullID, 10), Action: "create", New: map[string]any{
				"companyId": companyID, "from": from.Format(time.DateOnly), "to": to.Format(time.DateOnly),
				"voucherCount": len(vouchers),
			}})
	})
	if err != nil {
		return PullResult{}, fmt.Errorf("tally pull: %w", err)
	}
	return res, nil
}

// classify says what a voucher line is, from its ledger master, and the tax ledger's rate.
func classify(name string, l Ledger, partyName string) (kind string, rateBP int64) {
	switch {
	case name == partyName:
		return "party", 0
	case l.PrimaryGroup == "Sales Accounts":
		return "sales", 0
	case l.PrimaryGroup == "Duties & Taxes":
		switch l.DutyHead {
		case "IGST":
			return "igst", l.RateBP
		case "CGST":
			return "cgst", l.RateBP
		case "SGST/UTGST", "SGST", "UTGST":
			return "sgst", l.RateBP
		case "Cess":
			return "cess", l.RateBP
		}
	}
	return "other", 0
}

// financialYear returns the Indian financial year (April to March) of d, e.g. "2026-27".
func financialYear(d time.Time) string {
	y := d.Year()
	if d.Month() < time.April {
		y--
	}
	return fmt.Sprintf("%d-%02d", y, (y+1)%100)
}

func pgDate(t time.Time) pgtype.Date { return pgtype.Date{Time: t, Valid: true} }
