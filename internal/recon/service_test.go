package recon_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/companies"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/database/dbtest"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/recon"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tally"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tally/tallytest"
)

const gstin = "27AAACS1234Q1Z5"

type env struct {
	pool  *pgxpool.Pool
	user  auth.User
	co    companies.Company
	recon *recon.Service
	tally *tally.Service
}

func setup(t *testing.T) env {
	t.Helper()
	ctx := context.Background()
	pool := dbtest.New(t)
	u, err := auth.NewService(pool, time.Hour).CreateUser(ctx, "Test Firm", "trainee@example.test", "Test Trainee",
		auth.RoleTrainee, "a long test password")
	if err != nil {
		t.Fatal(err)
	}
	c, err := companies.NewService(pool).Create(ctx, "Test Firm", "Shree Test Traders Pvt Ltd", "AAACS1234Q", gstin)
	if err != nil {
		t.Fatal(err)
	}
	fake := tallytest.New()
	t.Cleanup(fake.Close)
	return env{pool: pool, user: u, co: c, recon: recon.NewService(pool), tally: tally.NewService(pool, tally.NewClient(fake.URL))}
}

func (e env) pullMonth(t *testing.T, year int, month time.Month) {
	t.Helper()
	from := time.Date(year, month, 1, 0, 0, 0, 0, time.UTC)
	if _, err := e.tally.Pull(context.Background(), e.user, e.co.ID, from, from.AddDate(0, 1, -1)); err != nil {
		t.Fatal(err)
	}
}

func (e env) upload(t *testing.T, path string) recon.FiledReturn {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	fr, err := e.recon.UploadFiled(context.Background(), e.user, e.co.ID, data)
	if err != nil {
		t.Fatal(err)
	}
	return fr
}

func countDiffs(fs []recon.StoredFinding) (diffs, notes int) {
	for _, f := range fs {
		if f.Kind == recon.KindNote {
			notes++
		} else {
			diffs++
		}
	}
	return
}

func TestRunCleanAndPlantedMonths(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	e.pullMonth(t, 2026, time.April)
	e.pullMonth(t, 2026, time.May)
	if fr := e.upload(t, "../forms/gstr1/testdata/filed-202604.json"); fr.GSTIN != gstin || fr.Period != "2026-04" {
		t.Errorf("uploaded %+v", fr)
	}
	e.upload(t, "testdata/filed-202605.json")

	if _, err := e.recon.Run(ctx, e.user, e.co.ID, gstin, "2026-04"); err != nil {
		t.Fatal(err)
	}
	april, err := e.recon.Latest(ctx, e.user, e.co.ID)
	if err != nil {
		t.Fatal(err)
	}
	if diffs, notes := countDiffs(april.Findings); diffs != 0 || notes != 1 {
		t.Errorf("April: %d differences and %d notes, want 0 and 1 (hsn not compared)", diffs, notes)
	}

	if _, err := e.recon.Run(ctx, e.user, e.co.ID, gstin, "2026-05"); err != nil {
		t.Fatal(err)
	}
	mayRun, err := e.recon.Latest(ctx, e.user, e.co.ID)
	if err != nil {
		t.Fatal(err)
	}
	if mayRun.Period != "2026-05" || mayRun.RanBy != "Test Trainee" {
		t.Errorf("latest run = %+v", mayRun.Run)
	}
	if diffs, _ := countDiffs(mayRun.Findings); diffs != 10 {
		t.Errorf("May: %d differences, want 10", diffs)
	}
	first := mayRun.Findings[0]
	if first.Kind != recon.KindB2BDiffers || first.BooksPaise == nil || *first.BooksPaise != 8000000 ||
		first.FiledPaise == nil || *first.FiledPaise != 7500000 || first.BooksSource != "Tally voucher INV-2605-002" {
		t.Errorf("first finding = %+v", first)
	}

	var audited int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE entity IN ('filed_return', 'recon_run')`).Scan(&audited); err != nil || audited != 4 {
		t.Errorf("audit rows = %d, %v; want 4 (2 uploads, 2 runs)", audited, err)
	}
}

func TestRunNeedsAPullAndAFiledReturn(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	if _, err := e.recon.Run(ctx, e.user, e.co.ID, gstin, "2026-04"); !errors.Is(err, recon.ErrNoFiledReturn) {
		t.Errorf("no filed return: err = %v", err)
	}
	e.upload(t, "../forms/gstr1/testdata/filed-202604.json")
	if _, err := e.recon.Run(ctx, e.user, e.co.ID, gstin, "2026-04"); !errors.Is(err, recon.ErrNoPull) {
		t.Errorf("no pull: err = %v", err)
	}
}

func TestUploadRejectsAnotherCompanysReturn(t *testing.T) {
	e := setup(t)
	other := []byte(`{"gstin":"29AABCK1234L1Z2","fp":"042026"}`)
	if _, err := e.recon.UploadFiled(context.Background(), e.user, e.co.ID, other); !errors.Is(err, recon.ErrGSTINNotCompanys) {
		t.Errorf("err = %v, want ErrGSTINNotCompanys", err)
	}
}

func TestOtherFirmCannotSeeOrRun(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	stranger := e.user
	stranger.FirmID++
	if _, err := e.recon.Latest(ctx, stranger, e.co.ID); !errors.Is(err, companies.ErrNotFound) {
		t.Errorf("Latest err = %v, want ErrNotFound", err)
	}
	if _, err := e.recon.Run(ctx, stranger, e.co.ID, gstin, "2026-04"); !errors.Is(err, companies.ErrNotFound) {
		t.Errorf("Run err = %v, want ErrNotFound", err)
	}
	data, _ := os.ReadFile("../forms/gstr1/testdata/filed-202604.json")
	if _, err := e.recon.UploadFiled(ctx, stranger, e.co.ID, data); !errors.Is(err, companies.ErrNotFound) {
		t.Errorf("UploadFiled err = %v, want ErrNotFound", err)
	}
}
