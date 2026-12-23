// Package companies holds a CA firm's client companies. Spec 1 adds onboarding; for now a
// company is created by the create-company command with one GSTIN.
package companies

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/audit"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/dbgen"
)

// Company is a client company of a CA firm.
type Company struct {
	ID        int64    `json:"id"`
	FirmID    int64    `json:"firmId"`
	LegalName string   `json:"legalName"`
	PAN       string   `json:"pan"`
	GSTINs    []string `json:"gstins"`
}

var ErrNotFound = errors.New("companies: not found")

var (
	panRe   = regexp.MustCompile(`^[A-Z]{5}[0-9]{4}[A-Z]$`)
	gstinRe = regexp.MustCompile(`^[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z][1-9A-Z]Z[0-9A-Z]$`)
)

// Service reads and creates companies.
type Service struct{ pool *pgxpool.Pool }

func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

// Create adds a company with one GSTIN to an existing firm. The GSTIN must contain the PAN.
func (s *Service) Create(ctx context.Context, firmName, legalName, pan, gstin string) (Company, error) {
	legalName = strings.TrimSpace(legalName)
	pan, gstin = strings.ToUpper(strings.TrimSpace(pan)), strings.ToUpper(strings.TrimSpace(gstin))
	switch {
	case legalName == "":
		return Company{}, errors.New("legal name is required")
	case !panRe.MatchString(pan):
		return Company{}, errors.New("PAN must look like AAAAA9999A")
	case !gstinRe.MatchString(gstin):
		return Company{}, errors.New("GSTIN must look like 99AAAAA9999A9Z9")
	case gstin[2:12] != pan:
		return Company{}, errors.New("GSTIN does not contain the company's PAN")
	}

	var c Company
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		firm, err := q.GetFirmByName(ctx, firmName)
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("no firm named %q; create a user for it first", firmName)
		}
		if err != nil {
			return err
		}
		row, err := q.CreateCompany(ctx, dbgen.CreateCompanyParams{FirmID: firm.ID, LegalName: legalName, Pan: pan})
		if err != nil {
			return err
		}
		if err := q.AddCompanyGSTIN(ctx, dbgen.AddCompanyGSTINParams{FirmID: firm.ID, CompanyID: row.ID, Gstin: gstin}); err != nil {
			return err
		}
		c = Company{ID: row.ID, FirmID: firm.ID, LegalName: row.LegalName, PAN: row.Pan, GSTINs: []string{gstin}}
		return audit.Record(ctx, tx, audit.Entry{FirmID: firm.ID, Entity: "company",
			EntityID: strconv.FormatInt(c.ID, 10), Action: "create", New: c})
	})
	if err != nil {
		return Company{}, fmt.Errorf("create company: %w", err)
	}
	return c, nil
}

// List returns the firm's companies by name.
func (s *Service) List(ctx context.Context, firmID int64) ([]Company, error) {
	rows, err := dbgen.New(s.pool).ListCompanies(ctx, firmID)
	if err != nil {
		return nil, err
	}
	out := make([]Company, len(rows))
	for i, r := range rows {
		out[i] = Company{ID: r.ID, FirmID: r.FirmID, LegalName: r.LegalName, PAN: r.Pan, GSTINs: r.Gstins}
	}
	return out, nil
}

// Get returns one of the firm's companies, or ErrNotFound (also for another firm's company).
func (s *Service) Get(ctx context.Context, firmID, id int64) (Company, error) {
	r, err := dbgen.New(s.pool).GetCompany(ctx, dbgen.GetCompanyParams{FirmID: firmID, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return Company{}, ErrNotFound
	}
	if err != nil {
		return Company{}, err
	}
	return Company{ID: r.ID, FirmID: r.FirmID, LegalName: r.LegalName, PAN: r.Pan, GSTINs: r.Gstins}, nil
}
