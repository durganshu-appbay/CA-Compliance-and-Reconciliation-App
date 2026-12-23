// Package companies holds a CA firm's client companies. Spec 1 adds onboarding; for now a
// company is created by the create-company command with one GSTIN.
package companies

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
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

// Create adds a company with one GSTIN to an existing firm, for the create-company command.
func (s *Service) Create(ctx context.Context, firmName, legalName, pan, gstin string) (Company, error) {
	firm, err := dbgen.New(s.pool).GetFirmByName(ctx, firmName)
	if errors.Is(err, pgx.ErrNoRows) {
		return Company{}, fmt.Errorf("no firm named %q; create a user for it first", firmName)
	}
	if err != nil {
		return Company{}, err
	}
	return s.create(ctx, firm.ID, 0, legalName, pan, []string{gstin})
}

// create adds a company; each GSTIN must contain the PAN. userID 0 means no signed-in user.
func (s *Service) create(ctx context.Context, firmID, userID int64, legalName, pan string, gstins []string) (Company, error) {
	legalName = strings.TrimSpace(legalName)
	pan = strings.ToUpper(strings.TrimSpace(pan))
	v := ValidationError{}
	if legalName == "" {
		v["legalName"] = "is required"
	}
	if !panRe.MatchString(pan) {
		v["pan"] = "must look like AAAAA9999A"
	}
	clean := make([]string, len(gstins))
	for i, g := range gstins {
		g = strings.ToUpper(strings.TrimSpace(g))
		clean[i] = g
		switch {
		case !gstinRe.MatchString(g):
			v["gstins."+strconv.Itoa(i)] = "must look like 99AAAAA9999A9Z9"
		case g[2:12] != pan:
			v["gstins."+strconv.Itoa(i)] = "does not contain the company's PAN"
		case slices.Contains(clean[:i], g):
			v["gstins."+strconv.Itoa(i)] = g + " is listed twice"
		}
	}
	if len(v) > 0 {
		return Company{}, v
	}

	var c Company
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		row, err := q.CreateCompany(ctx, dbgen.CreateCompanyParams{FirmID: firmID, LegalName: legalName, Pan: pan})
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "companies_firm_id_pan_key" {
			return ValidationError{"pan": "A company with this PAN already exists in your firm."}
		}
		if err != nil {
			return err
		}
		for _, g := range clean {
			if err := q.AddCompanyGSTIN(ctx, dbgen.AddCompanyGSTINParams{FirmID: firmID, CompanyID: row.ID, Gstin: g}); err != nil {
				return err
			}
		}
		c = Company{ID: row.ID, FirmID: firmID, LegalName: row.LegalName, PAN: row.Pan, GSTINs: clean}
		return audit.Record(ctx, tx, audit.Entry{FirmID: firmID, UserID: userID, Entity: "company",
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
