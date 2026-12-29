package recon_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/companies"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/documents"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/database/dbtest"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/portal"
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
	docs  *documents.Service
	fake  *tallytest.Fake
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
	store, err := documents.NewLocalStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	docs := documents.NewService(pool, store)
	docs.ReadWith(portal.NewService(pool))
	return env{pool: pool, user: u, co: c, recon: recon.NewService(pool), tally: tally.NewService(pool, tally.NewClient(fake.URL)), docs: docs, fake: fake}
}

// syncBooks links the recorded Tally test company and syncs 2026-27 (April and May hold vouchers).
func (e env) syncBooks(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	if _, err := e.tally.Link(ctx, e.user, e.co.ID, "6f6dba9d-b9fe-482f-b6bc-5e971f515371"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.tally.Sync(ctx, e.user, e.co.ID, "2026-27", tally.Full); err != nil {
		t.Fatal(err)
	}
}

// upload uploads a filed GSTR-1 JSON on the Documents tab, as GST portal downloads for the month.
func (e env) upload(t *testing.T, path, period string) documents.File {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	f, err := e.docs.Upload(context.Background(), e.user, e.co.ID, "GST_FILED", period, "gstr1.json", data)
	if err != nil {
		t.Fatal(err)
	}
	return f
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
	e.syncBooks(t)
	e.upload(t, "testdata/recorded-filed-202604.json", "2026-04")
	e.upload(t, "testdata/recorded-filed-202605.json", "2026-05")

	if _, err := e.recon.Run(ctx, e.user, e.co.ID, "gstr1", gstin, "2026-04"); err != nil {
		t.Fatal(err)
	}
	april, err := e.recon.Latest(ctx, e.user, e.co.ID, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if diffs, notes := countDiffs(april.Findings); diffs != 0 || notes != 1 {
		t.Errorf("April: %d differences and %d notes, want 0 and 1 (hsn not compared)", diffs, notes)
	}

	if _, err := e.recon.Run(ctx, e.user, e.co.ID, "gstr1", gstin, "2026-05"); err != nil {
		t.Fatal(err)
	}
	mayRun, err := e.recon.Latest(ctx, e.user, e.co.ID, "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if mayRun.Period != "2026-05" || mayRun.RanBy != "Test Trainee" {
		t.Errorf("latest run = %+v", mayRun.Run)
	}
	// Planted: Sales 5 filed at Rs 28,000 not Rs 30,000 (taxable, CGST, SGST, value), Sales 6 not
	// filed, invoice 9 filed but not in the books, an unregistered sale filed but not in the books,
	// and the four month totals that follow from them.
	if diffs, _ := countDiffs(mayRun.Findings); diffs != 11 {
		t.Errorf("May: %d differences, want 11", diffs)
	}
	first := mayRun.Findings[0]
	if first.Kind != recon.KindB2BDiffers || first.BooksPaise == nil || *first.BooksPaise != 3000000 ||
		first.FiledPaise == nil || *first.FiledPaise != 2800000 || first.BooksSource != "Tally voucher 5" {
		t.Errorf("first finding = %+v", first)
	}

	var audited int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE entity IN ('portal_read', 'recon_run')`).Scan(&audited); err != nil || audited != 4 {
		t.Errorf("audit rows = %d, %v; want 4 (2 files read, 2 runs)", audited, err)
	}
}

func TestRunNeedsSyncedBooksAndAFiledReturn(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	filed := e.upload(t, "testdata/recorded-filed-202604.json", "2026-04")
	if _, err := e.recon.Run(ctx, e.user, e.co.ID, "gstr1", gstin, "2026-04"); !errors.Is(err, recon.ErrNoBooks) {
		t.Errorf("no synced books: err = %v", err)
	}
	e.syncBooks(t)
	if _, err := e.recon.Run(ctx, e.user, e.co.ID, "gstr1", gstin, "2026-04"); err != nil {
		t.Errorf("books and filed return: err = %v", err)
	}
	// A removed file is not used.
	if err := e.docs.Remove(ctx, e.user, e.co.ID, filed.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.recon.Run(ctx, e.user, e.co.ID, "gstr1", gstin, "2026-04"); !errors.Is(err, recon.ErrNoFiledReturn) {
		t.Errorf("filed return removed: err = %v", err)
	}
}

func TestOtherFirmCannotSeeOrRun(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	stranger := e.user
	stranger.FirmID++
	if _, err := e.recon.Latest(ctx, stranger, e.co.ID, "", "", ""); !errors.Is(err, companies.ErrNotFound) {
		t.Errorf("Latest err = %v, want ErrNotFound", err)
	}
	if _, err := e.recon.Run(ctx, stranger, e.co.ID, "gstr1", gstin, "2026-04"); !errors.Is(err, companies.ErrNotFound) {
		t.Errorf("Run err = %v, want ErrNotFound", err)
	}
}
