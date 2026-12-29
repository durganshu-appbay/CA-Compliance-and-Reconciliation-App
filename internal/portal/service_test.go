package portal_test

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
)

// Invented firm, company and files only.
type env struct {
	pool   *pgxpool.Pool
	u      auth.User
	coID   int64
	docs   *documents.Service
	portal *portal.Service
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
	co, err := companies.NewService(pool).Create(ctx, "Test Firm", "Shree Test Traders Pvt Ltd", "AAACS1234Q", "27AAACS1234Q1Z5")
	if err != nil {
		t.Fatal(err)
	}
	store, err := documents.NewLocalStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	docs := documents.NewService(pool, store)
	p := portal.NewService(pool)
	docs.ReadWith(p)
	return env{pool: pool, u: u, coID: co.ID, docs: docs, portal: p}
}

func (e env) upload(t *testing.T, code, period, name, path string) documents.File {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	f, err := e.docs.Upload(context.Background(), e.u, e.coID, code, period, name, data)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func (e env) count(t *testing.T, query string) int {
	t.Helper()
	var n int
	if err := e.pool.QueryRow(context.Background(), query).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestEachDownloadIsStored(t *testing.T) {
	e := setup(t)
	e.upload(t, "GSTR2B", "2026-04", "2b.json", "gstr2b/testdata/gstr2b-202604.json")
	e.upload(t, "GST_FILED", "2026-04", "3b.pdf", "gstr3b/testdata/gstr3b-202604.pdf")
	e.upload(t, "GST_FILED", "2026-04", "1.json", "../recon/testdata/recorded-filed-202604.json")
	e.upload(t, "FORM168_AIS", "2026-27", "168.txt", "form26as/testdata/form168-2026-27.txt")

	checks := map[string]int{
		`SELECT count(*) FROM gstr2b_documents`:                                    8,
		`SELECT count(*) FROM gstr2b_documents WHERE part = 'docRejdata'`:          1,
		`SELECT count(*) FROM gstr2b_summary`:                                      9,
		`SELECT count(*) FROM gstr3b_values WHERE paise IS NULL`:                   0,
		`SELECT count(*) FROM gstr3b_values WHERE tbl = '3.2'`:                     4,
		`SELECT count(*) FROM tds_entries`:                                         5,
		`SELECT count(*) FROM tds_entries WHERE part = 'VI'`:                       1,
		`SELECT count(*) FROM filed_returns WHERE document_id IS NOT NULL`:         1,
		`SELECT count(*) FROM audit_log WHERE entity = 'portal_read'`:              4,
		`SELECT sum(cgst_paise)::int FROM gstr2b_documents WHERE part = 'docdata'`: 180000 + 112500 + 9000 + 22500 + 15000,
	}
	for q, want := range checks {
		if got := e.count(t, q); got != want {
			t.Errorf("%s = %d, want %d", q, got, want)
		}
	}
	reads, err := e.portal.List(context.Background(), e.u, e.coID)
	if err != nil || len(reads) != 4 {
		t.Fatalf("List = %d reads, %v", len(reads), err)
	}
	if reads[0].Period != "2026-27" || reads[0].Kind != portal.KindForm26AS {
		t.Errorf("newest period first: %+v", reads[0])
	}
}

func TestReplaceKeepsWhatWasReadBefore(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	old := e.upload(t, "GSTR2B", "2026-04", "2b.json", "gstr2b/testdata/gstr2b-202604.json")
	data, err := os.ReadFile("gstr2b/testdata/gstr2b-202604.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.docs.Replace(ctx, e.u, e.coID, old.ID, "2b-again.json", data); err != nil {
		t.Fatal(err)
	}
	if n := e.count(t, `SELECT count(*) FROM portal_reads`); n != 2 {
		t.Errorf("%d reads stored, want 2 (the old one is kept)", n)
	}
	reads, err := e.portal.List(ctx, e.u, e.coID)
	if err != nil || len(reads) != 1 || reads[0].FileName != "2b-again.json" {
		t.Errorf("List = %+v, %v; want only the current file", reads, err)
	}
}

func TestOtherFilesInPortalSlotsAreNotRead(t *testing.T) {
	e := setup(t)
	e.upload(t, "GSTR2B", "2026-04", "2b.pdf", "gstr3b/testdata/not-gstr3b.pdf")
	reads, err := e.portal.List(context.Background(), e.u, e.coID)
	if err != nil || len(reads) != 1 || reads[0].Kind != portal.KindNotRead {
		t.Errorf("List = %+v, %v", reads, err)
	}
	// Documents that are not portal downloads get nothing.
	e.upload(t, "PAN", "", "pan.pdf", "gstr3b/testdata/not-gstr3b.pdf")
	if n := e.count(t, `SELECT count(*) FROM portal_reads`); n != 1 {
		t.Errorf("%d reads, want 1", n)
	}
}

func TestOtherFirmCannotList(t *testing.T) {
	e := setup(t)
	stranger := e.u
	stranger.FirmID++
	if _, err := e.portal.List(context.Background(), stranger, e.coID); !errors.Is(err, companies.ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}
