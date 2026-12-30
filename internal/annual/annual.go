// Package annual checks the annual returns against the books (plan 2.6: "Tally trial balance vs
// financial statements, Form 26 (3CD), Form 66 (29B) and ITR"). For now the ITR-6 is read and
// its trading account, profit and loss account and balance sheet totals are compared with the
// trial balance worked out from the Tally books. Other annual forms are stored, not read yet.
//
// [ASSUMPTION] needs CA check: which Tally groups make each figure (see figures below), and that
// the ITR's figures are compared after rounding the books to whole rupees.
package annual

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/dbgen"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/money"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/portal/itr"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tally"
)

// ErrNoReturn is returned when no ITR has been read for the financial year.
var ErrNoReturn = errors.New("annual: no ITR-6 JSON has been uploaded for this financial year")

// KindITRDiffers is a figure of the ITR that differs from the books.
const KindITRDiffers = "itr_differs"

// Issue is a difference between the ITR and the books, in the shape the reconciliation stores.
type Issue struct {
	Kind, Field, Key, Message string
	Books, Other              *money.Paise
	BooksSource, OtherSource  string
}

// Summary is what is stored when an ITR is read: its year and figures in rupees.
type Summary struct {
	AssessmentYear string           `json:"assessmentYear"`
	PAN            string           `json:"pan"`
	Rupees         map[string]int64 `json:"rupees"`
}

// figure says how the books make one ITR figure from the trial balance at the year's end.
type figure struct {
	key, label, books string
	of                func(tally.TBRow) int64 // the ledger's part of the figure, in paise
}

// assetGroups are Tally's reserved groups on the assets side of its balance sheet; a ledger's
// primary group is the reserved group it sits under (Tally's $_PrimaryGroup), such as Sundry
// Debtors. Duties & Taxes is a liability group, so input tax credit is not counted as an asset.
// Debits are negative and credits positive, as Tally signs them.
var assetGroups = map[string]bool{
	"Fixed Assets": true, "Investments": true, "Current Assets": true, "Misc. Expenses (ASSET)": true,
	"Bank Accounts": true, "Cash-in-Hand": true, "Deposits (Asset)": true, "Loans & Advances (Asset)": true,
	"Stock-in-Hand": true, "Sundry Debtors": true,
}

var figures = []figure{
	{itr.RevenueFromOperations, "Revenue from operations", "Books: ledgers under Sales Accounts",
		func(r tally.TBRow) int64 { return when(r.PrimaryGroup == "Sales Accounts", closing(r)) }},
	{itr.Purchases, "Purchases", "Books: ledgers under Purchase Accounts",
		func(r tally.TBRow) int64 { return when(r.PrimaryGroup == "Purchase Accounts", -closing(r)) }},
	{itr.ProfitBeforeTax, "Profit before tax", "Books: income less expenses of the year (closing stock is not in the books read)",
		func(r tally.TBRow) int64 { return when(r.Revenue, closing(r)) }},
	{itr.TotalAssets, "Total assets", "Books: closing balances of the asset groups (closing stock is not in the books read)",
		func(r tally.TBRow) int64 { return when(!r.Revenue && assetGroups[r.PrimaryGroup], -closing(r)) }},
}

func when(ok bool, v int64) int64 {
	if ok {
		return v
	}
	return 0
}

// closing is the ledger's balance at the end of the year.
func closing(r tally.TBRow) int64 {
	if len(r.Months) == 0 {
		return r.Opening
	}
	return r.Months[len(r.Months)-1].Closing
}

// ITRIssues compares the ITR read for the financial year with the books.
func ITRIssues(ctx context.Context, q *dbgen.Queries, firmID, companyID int64, fy string) ([]Issue, error) {
	read, err := q.CurrentITRRead(ctx, dbgen.CurrentITRReadParams{CompanyID: companyID, Period: fy})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNoReturn
	}
	if err != nil {
		return nil, err
	}
	var s Summary
	if err := json.Unmarshal(read.Summary, &s); err != nil {
		return nil, err
	}
	tb, err := tally.TrialBalanceOf(ctx, q, firmID, companyID, fy)
	if err != nil {
		return nil, err
	}
	return compare(s, tb, fmt.Sprintf("ITR-6 for AY %s (%s)", s.AssessmentYear, read.OriginalName)), nil
}

func compare(s Summary, tb tally.TrialBalance, source string) []Issue {
	var out []Issue
	for _, f := range figures {
		filed, ok := s.Rupees[f.key]
		if !ok {
			continue // the return leaves it out: nothing to compare
		}
		var books int64
		for _, r := range tb.Ledgers {
			books += f.of(r)
		}
		if rupees(books) == filed {
			continue
		}
		b, o := money.Paise(books), money.Paise(filed*100)
		diff := o - b
		if diff < 0 {
			diff = -diff
		}
		out = append(out, Issue{Kind: KindITRDiffers, Field: f.key, Key: "year", Books: &b, Other: &o,
			BooksSource: f.books, OtherSource: source,
			Message: fmt.Sprintf("%s in the ITR differs by %s from the books.", f.label, diff)})
	}
	return out
}

// rupees rounds paise to whole rupees, half away from zero, as the return shows amounts.
func rupees(p int64) int64 {
	if p < 0 {
		return -((-p + 50) / 100)
	}
	return (p + 50) / 100
}
