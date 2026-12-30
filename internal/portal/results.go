package portal

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/companies"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/documents"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/audit"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/dbgen"
	"github.com/jackc/pgx/v5"
)

// SubmissionResult is what a portal said about a file the app made (ECR, ESIC, TDS statement), as
// a person recorded it, so we learn whether the portals accept the app's files.
type SubmissionResult struct {
	ID         int64     `json:"id"`
	Kind       string    `json:"kind"`   // ecr, esic or tds
	Period     string    `json:"period"` // "2026-04", or "2026-27 Q1" for TDS
	Result     string    `json:"result"` // accepted or rejected
	Note       string    `json:"note"`
	RecordedBy string    `json:"recordedBy"`
	RecordedAt time.Time `json:"recordedAt"`
}

var (
	monthPeriodRe   = regexp.MustCompile(`^[0-9]{4}-(0[1-9]|1[0-2])$`)
	quarterPeriodRe = regexp.MustCompile(`^[0-9]{4}-[0-9]{2} Q[1-4]$`)
)

// RecordResult records what a portal said about one of the company's files (any role). A
// rejection needs a note (the portal's message). It is audited.
func (s *Service) RecordResult(ctx context.Context, u auth.User, companyID int64, r SubmissionResult) (SubmissionResult, error) {
	r.Note = strings.TrimSpace(r.Note)
	v := documents.ValidationError{}
	switch r.Kind {
	case "ecr", "esic":
		if !monthPeriodRe.MatchString(r.Period) {
			v["period"] = "Choose the month."
		}
	case "tds":
		if !quarterPeriodRe.MatchString(r.Period) {
			v["period"] = "Choose the year and quarter, such as 2026-27 Q1."
		}
	default:
		v["kind"] = "must be ecr, esic or tds"
	}
	if r.Result != "accepted" && r.Result != "rejected" {
		v["result"] = "must be accepted or rejected"
	}
	if r.Result == "rejected" && r.Note == "" {
		v["note"] = "Write what the portal said."
	}
	if len(v) > 0 {
		return SubmissionResult{}, v
	}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		ok, err := q.CompanyInFirm(ctx, dbgen.CompanyInFirmParams{ID: companyID, FirmID: u.FirmID})
		if err != nil {
			return err
		}
		if !ok {
			return companies.ErrNotFound
		}
		if r.ID, err = q.AddSubmissionResult(ctx, dbgen.AddSubmissionResultParams{FirmID: u.FirmID, CompanyID: companyID,
			Kind: r.Kind, Period: r.Period, Result: r.Result, Note: r.Note, RecordedBy: u.ID}); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{FirmID: u.FirmID, UserID: u.ID, Entity: "portal_submission_result",
			EntityID: strconv.FormatInt(r.ID, 10), Action: "record", New: map[string]any{"companyId": companyID, "kind": r.Kind,
				"period": r.Period, "result": r.Result, "note": r.Note}})
	})
	if err != nil {
		return SubmissionResult{}, err
	}
	r.RecordedBy, r.RecordedAt = u.Name, time.Now()
	return r, nil
}

// Results lists what the portals said about the company's files, newest first.
func (s *Service) Results(ctx context.Context, u auth.User, companyID int64) ([]SubmissionResult, error) {
	q := dbgen.New(s.pool)
	ok, err := q.CompanyInFirm(ctx, dbgen.CompanyInFirmParams{ID: companyID, FirmID: u.FirmID})
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, companies.ErrNotFound
	}
	rows, err := q.SubmissionResults(ctx, dbgen.SubmissionResultsParams{CompanyID: companyID, FirmID: u.FirmID})
	if err != nil {
		return nil, err
	}
	out := make([]SubmissionResult, len(rows))
	for i, r := range rows {
		out[i] = SubmissionResult{ID: r.ID, Kind: r.Kind, Period: r.Period, Result: r.Result, Note: r.Note,
			RecordedBy: r.RecordedByName, RecordedAt: r.RecordedAt.Time}
	}
	return out, nil
}
