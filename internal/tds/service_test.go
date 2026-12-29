package tds_test

import (
	"context"
	"errors"
	"os"
	"strings"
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
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tds"
)

const gstin = "27AAACS1234Q1Z5"

// Invented firm and company; the books are the recorded invented Tally test company, whose
// Journal 1 deducts Rs 1,000 TDS on Rs 50,000 of contract charges and Payment 4 pays it.
type env struct {
	pool    *pgxpool.Pool
	u       auth.User
	coID    int64
	s       *tds.Service
	tdsGUID string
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
	co, err := companies.NewService(pool).Create(ctx, "Test Firm", "Shree Test Traders Pvt Ltd", "AAACS1234Q", gstin)
	if err != nil {
		t.Fatal(err)
	}
	fake := tallytest.New()
	t.Cleanup(fake.Close)
	ts := tally.NewService(pool, tally.NewClient(fake.URL))
	if _, err := ts.Link(ctx, u, co.ID, "6f6dba9d-b9fe-482f-b6bc-5e971f515371"); err != nil {
		t.Fatal(err)
	}
	if _, err := ts.Sync(ctx, u, co.ID, "2026-27", tally.Full); err != nil {
		t.Fatal(err)
	}
	ledgers, _, err := ts.Ledgers(ctx, u, co.ID)
	if err != nil {
		t.Fatal(err)
	}
	e := env{pool: pool, u: u, coID: co.ID, s: tds.NewService(pool, os.Getenv("CA_FVU_DIR"))}
	for _, l := range ledgers {
		if l.Name == "TDS Payable 194C" {
			e.tdsGUID = l.GUID
			if err := ts.SetCategory(ctx, u, co.ID, l.GUID, "tds"); err != nil {
				t.Fatal(err)
			}
		}
	}
	return e
}

func TestStatementWaitsForDetailsThenIsBuilt(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	st, err := e.s.Settings(ctx, e.u, e.coID, "2026-27")
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Ledgers) != 1 || st.Ledgers[0].Name != "TDS Payable 194C" || st.Ledgers[0].Section != "" {
		t.Errorf("ledgers = %+v", st.Ledgers)
	}
	if len(st.Challans) != 1 || st.Challans[0].AmountPaise != 100000 || st.Challans[0].VoucherGUID == "" {
		t.Fatalf("challans = %+v", st.Challans)
	}
	if st.Deductor.Type != "" || st.Deductor.Saved {
		t.Errorf("deductor = %+v", st.Deductor)
	}

	v, _, err := e.s.Statement(ctx, e.u, e.coID, "2026-27", "Q1")
	if err != nil {
		t.Fatal(err)
	}
	problems := strings.Join(v.Problems, "; ")
	for _, want := range []string{"TAN", "section code", "BSR code", "responsible person's name"} {
		if !strings.Contains(problems, want) {
			t.Errorf("problems %q do not name %s", problems, want)
		}
	}
	if _, err := e.s.File(ctx, e.u, e.coID, "2026-27", "Q1"); !errors.Is(err, tds.ErrNotReady) {
		t.Errorf("file before the details: err = %v", err)
	}

	// Enter what Tally does not hold.
	if _, err := e.pool.Exec(ctx, `UPDATE companies SET tan = 'PNES12345B' WHERE id = $1`, e.coID); err != nil {
		t.Fatal(err)
	}
	if err := e.s.SetLedgerSection(ctx, e.u, e.coID, e.tdsGUID, "1024"); err != nil {
		t.Fatal(err)
	}
	if err := e.s.SetLedgerSection(ctx, e.u, e.coID, e.tdsGUID, "9999"); !errors.Is(err, tds.ErrBadRequest) {
		t.Errorf("unknown section: err = %v", err)
	}
	if err := e.s.SaveChallan(ctx, e.u, e.coID, st.Challans[0].VoucherGUID, tds.ChallanInput{BSR: "0510002", Serial: "12345"}); err != nil {
		t.Fatal(err)
	}
	if err := e.s.SaveChallan(ctx, e.u, e.coID, st.Challans[0].VoucherGUID, tds.ChallanInput{BSR: "51", Serial: "1"}); !errors.Is(err, tds.ErrBadRequest) {
		t.Errorf("short BSR code: err = %v", err)
	}
	if err := e.s.SaveDeductor(ctx, e.u, e.coID, tds.DeductorDetails{Type: "K", Address: [5]string{"12 TEST ROAD", "", "", "", "PUNE"},
		State: "19", Pincode: "411001", Email: "accounts@example.com", Phone: "2012345678", RespName: "RAVI TEST",
		RespDesignation: "DIRECTOR", RespPAN: "ABCPS5678K", RespAddress: "12 TEST ROAD", RespState: "19", RespPincode: "411001",
		RespEmail: "ravi@example.com", RespPhone: "9876543210"}); err != nil {
		t.Fatal(err)
	}
	v, text, err := e.s.Statement(ctx, e.u, e.coID, "2026-27", "Q1")
	if err != nil {
		t.Fatal(err)
	}
	if !v.Ready || len(v.Lines) != 1 || v.Lines[0].Tax != 100000 || v.Lines[0].PAN != "AAAPC4444D" || len(v.Unpaid) != 0 {
		t.Fatalf("statement = %+v", v)
	}
	if !strings.Contains(text, "^PNES12345B^") || !strings.Contains(text, "^AAAPC4444D^Contractor Services^") ||
		!strings.Contains(text, "^0510002^^12345^^02052026^") {
		t.Errorf("text = %s", text)
	}
	var audited int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE entity IN ('tds_ledger_section', 'tds_challan', 'tds_deductor')`).Scan(&audited); err != nil || audited != 3 {
		t.Errorf("audit entries = %d, %v", audited, err)
	}
}

func TestRateCheckFindsTheWrongSection(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	r := recon.NewService(e.pool)
	// Clean: 2% of Rs 50,000 is the Rs 1,000 deducted.
	if err := e.s.SetLedgerSection(ctx, e.u, e.coID, e.tdsGUID, "1024"); err != nil {
		t.Fatal(err)
	}
	res, err := r.Run(ctx, e.u, e.coID, "tds_rates", gstin, "2026-04")
	if err != nil || res.Differences != 0 || res.Notes != 0 {
		t.Fatalf("clean: %+v, %v", res, err)
	}
	// Planted: the contractor is an individual (section 1023, 1%), so Rs 500 was due, not Rs 1,000.
	if err := e.s.SetLedgerSection(ctx, e.u, e.coID, e.tdsGUID, "1023"); err != nil {
		t.Fatal(err)
	}
	if res, err = r.Run(ctx, e.u, e.coID, "tds_rates", gstin, "2026-04"); err != nil || res.Differences != 1 {
		t.Fatalf("planted: %+v, %v", res, err)
	}
	run, _ := r.Latest(ctx, e.u, e.coID, "tds_rates", gstin, "2026-04")
	f := run.Findings[0]
	if f.Kind != tds.KindRateDiffers || *f.BooksPaise != 100000 || *f.FiledPaise != 50000 || len(f.Affects) == 0 {
		t.Errorf("finding = %+v", f)
	}
}

func TestForm168AgainstTheBooks(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	r := recon.NewService(e.pool)
	if _, err := r.Run(ctx, e.u, e.coID, "form168", gstin, "2026-05"); !errors.Is(err, recon.ErrNoForm168) {
		t.Errorf("before the upload: err = %v", err)
	}
	store, err := documents.NewLocalStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	docs := documents.NewService(e.pool, store)
	docs.ReadWith(portal.NewService(e.pool))
	data, err := os.ReadFile("../portal/form26as/testdata/form168-2026-27.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := docs.Upload(ctx, e.u, e.coID, "FORM168_AIS", "2026-27", "168.txt", data); err != nil {
		t.Fatal(err)
	}
	// The books hold no TDS deducted by customers: both deductors of Part I are not in the books,
	// the year's total differs, and a deductor with an unbooked entry is noted.
	res, err := r.Run(ctx, e.u, e.coID, "form168", gstin, "2026-05")
	if err != nil {
		t.Fatal(err)
	}
	run, _ := r.Latest(ctx, e.u, e.coID, "form168", gstin, "2026-05")
	count := map[string]int{}
	for _, f := range run.Findings {
		count[f.Kind]++
	}
	if count[tds.Kind168NotInBooks] != 2 || count[tds.Kind168Total] != 1 || res.Notes != 1 {
		t.Errorf("result %+v, findings %v", res, count)
	}
}
