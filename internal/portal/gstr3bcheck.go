package portal

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/companies"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/documents"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/audit"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/dbgen"
)

// CheckedCell is one figure of a filed GSTR-3B as a person checked it. Origin is "read" (as read
// from the PDF), "corrected" (read, then changed) or "typed" (not read, entered by hand).
type CheckedCell struct {
	Table  string `json:"table"`
	Row    string `json:"row"`
	Column string `json:"column"`
	Place  string `json:"place,omitempty"`
	Label  string `json:"label"`
	Paise  *int64 `json:"paise"` // nil: blank
	Origin string `json:"origin,omitempty"`
}

// GSTR3BCheck is the newest check of a read.
type GSTR3BCheck struct {
	GSTIN     string        `json:"gstin"`
	CheckedBy string        `json:"checkedBy"`
	CheckedAt time.Time     `json:"checkedAt"`
	Cells     []CheckedCell `json:"cells"`
	Read      int           `json:"read"`
	Corrected int           `json:"corrected"`
	Typed     int           `json:"typed"`
}

// CheckInput is what the person saves: every figure of the read (blank ones as nil), and the
// GSTIN when the layout was not recognised.
type CheckInput struct {
	GSTIN string        `json:"gstin"`
	Cells []CheckedCell `json:"cells"`
}

func cellKey(t, r, c, p string) string { return t + "|" + r + "|" + c + "|" + p }

// CheckGSTR3B saves a person's check of the figures read from a filed GSTR-3B PDF (any role, as
// with uploads). Reconciliation uses only checked figures. It is recorded in the audit log, with
// each figure that was corrected or typed.
func (s *Service) CheckGSTR3B(ctx context.Context, u auth.User, companyID, readID int64, in CheckInput) (GSTR3BCheck, error) {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		rd, err := q.GSTR3BReadOfCompany(ctx, dbgen.GSTR3BReadOfCompanyParams{ID: readID, CompanyID: companyID, FirmID: u.FirmID})
		if errors.Is(err, pgx.ErrNoRows) {
			return companies.ErrNotFound
		}
		if err != nil {
			return err
		}
		gstin := rd.Gstin
		if gstin == "" { // not recognised: the person says which GSTIN it is
			gs, err := q.ListCompanyGSTINs(ctx, companyID)
			if err != nil {
				return err
			}
			if !slices.ContainsFunc(gs, func(g dbgen.ListCompanyGSTINsRow) bool { return g.Gstin == in.GSTIN }) {
				return documents.ValidationError{"gstin": "choose one of the company's GSTINs"}
			}
			gstin = in.GSTIN
		}
		read, err := q.GSTR3BFiledValues(ctx, readID)
		if err != nil {
			return err
		}
		given := map[string]CheckedCell{}
		for _, c := range in.Cells {
			given[cellKey(c.Table, c.Row, c.Column, c.Place)] = c
		}
		if len(given) != len(read) {
			return documents.ValidationError{"cells": fmt.Sprintf("give all %d figures of the return (blank ones as empty)", len(read))}
		}
		checkID, err := q.CreateGSTR3BCheck(ctx, dbgen.CreateGSTR3BCheckParams{FirmID: u.FirmID, ReadID: readID, Gstin: gstin, CheckedBy: u.ID})
		if err != nil {
			return err
		}
		rows := make([]dbgen.InsertGSTR3BCheckedValuesParams, len(read))
		var changes []map[string]any
		for i, r := range read {
			c, ok := given[cellKey(r.Tbl, r.RowKey, r.Col, r.Place)]
			if !ok {
				return documents.ValidationError{"cells": "figure " + r.Tbl + " " + r.RowKey + " " + r.Col + " is missing"}
			}
			if c.Paise != nil && *c.Paise < 0 {
				return documents.ValidationError{"cells": "figure " + r.Tbl + " " + r.RowKey + " " + r.Col + " is negative"}
			}
			origin := "read"
			switch {
			case !r.Paise.Valid && c.Paise != nil:
				origin = "typed"
			case r.Paise.Valid && (c.Paise == nil || *c.Paise != r.Paise.Int64):
				origin = "corrected"
			}
			v := pgtype.Int8{}
			if c.Paise != nil {
				v = pgtype.Int8{Int64: *c.Paise, Valid: true}
			}
			rows[i] = dbgen.InsertGSTR3BCheckedValuesParams{CheckID: checkID, Tbl: r.Tbl, RowKey: r.RowKey, Col: r.Col,
				Place: r.Place, Label: r.Label, Paise: v, Origin: origin}
			if origin != "read" {
				var old any
				if r.Paise.Valid {
					old = r.Paise.Int64
				}
				changes = append(changes, map[string]any{"cell": r.Tbl + " " + r.RowKey + " " + r.Col + " " + r.Place, "old": old, "new": c.Paise, "origin": origin})
			}
		}
		if _, err := q.InsertGSTR3BCheckedValues(ctx, rows); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{FirmID: u.FirmID, UserID: u.ID, Entity: "gstr3b_check",
			EntityID: strconv.FormatInt(readID, 10), Action: "check", New: map[string]any{"gstin": gstin, "changes": changes}})
	})
	if err != nil {
		return GSTR3BCheck{}, err
	}
	c, err := latestCheck(ctx, dbgen.New(s.pool), readID)
	if err != nil || c == nil {
		return GSTR3BCheck{}, err
	}
	return *c, nil
}

// latestCheck is the newest check of a read, nil when it has none.
func latestCheck(ctx context.Context, q *dbgen.Queries, readID int64) (*GSTR3BCheck, error) {
	c, err := q.LatestGSTR3BCheck(ctx, readID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	vals, err := q.GSTR3BCheckedValues(ctx, c.ID)
	if err != nil {
		return nil, err
	}
	out := &GSTR3BCheck{GSTIN: c.Gstin, CheckedBy: c.CheckedByName, CheckedAt: c.CheckedAt.Time, Cells: make([]CheckedCell, len(vals))}
	for i, v := range vals {
		cell := CheckedCell{Table: v.Tbl, Row: v.RowKey, Column: v.Col, Place: v.Place, Label: v.Label, Origin: v.Origin}
		if v.Paise.Valid {
			p := v.Paise.Int64
			cell.Paise = &p
		}
		out.Cells[i] = cell
		switch v.Origin {
		case "read":
			out.Read++
		case "corrected":
			out.Corrected++
		case "typed":
			out.Typed++
		}
	}
	return out, nil
}
