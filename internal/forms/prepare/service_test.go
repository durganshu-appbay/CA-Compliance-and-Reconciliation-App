package prepare_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/companies"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/documents"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/forms/gstr1"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/forms/prepare"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/database/dbtest"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/portal"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/recon"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tally"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tally/tallytest"
)

const gstin = "27AAACS1234Q1Z5"

// Invented firm and company; the books are the recorded invented Tally test company.
type env struct {
	pool *pgxpool.Pool
	u    auth.User
	coID int64
	s    *prepare.Service
	docs *documents.Service
	t    *tally.Service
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
	store, err := documents.NewLocalStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	docs := documents.NewService(pool, store)
	docs.ReadWith(portal.NewService(pool))
	fake := tallytest.New()
	t.Cleanup(fake.Close)
	return env{pool: pool, u: u, coID: co.ID, s: prepare.NewService(pool), docs: docs, t: tally.NewService(pool, tally.NewClient(fake.URL))}
}

func (e env) sync(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	if _, err := e.t.Link(ctx, e.u, e.coID, "6f6dba9d-b9fe-482f-b6bc-5e971f515371"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.t.Sync(ctx, e.u, e.coID, "2026-27", tally.Full); err != nil {
		t.Fatal(err)
	}
}

func (e env) upload2B(t *testing.T) {
	t.Helper()
	data, err := os.ReadFile("../../portal/gstr2b/testdata/gstr2b-202604.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.docs.Upload(context.Background(), e.u, e.coID, "GSTR2B", "2026-04", "2b.json", data); err != nil {
		t.Fatal(err)
	}
}

func value(d prepare.Detail, key string) *int64 {
	for _, f := range d.Fields {
		if f.Key == key {
			return f.Paise
		}
	}
	return nil
}

// The GSTR-1 prepared from April's books matches the hand-checked filed April return exactly.
func TestGSTR1MatchesTheHandCheckedReturn(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	e.sync(t)
	d, err := e.s.Prepare(ctx, e.u, e.coID, "GSTR1", gstin, "2026-04")
	if err != nil {
		t.Fatal(err)
	}
	file, name, err := e.s.File(ctx, e.u, e.coID, d.ID)
	if err != nil || name != "GSTR1-27AAACS1234Q1Z5-2026-04.json" {
		t.Fatalf("file %q: %v", name, err)
	}
	prepared, err := gstr1.ParseFiled(file)
	if err != nil {
		t.Fatalf("the prepared JSON does not read as a GSTR-1: %v\n%s", err, file)
	}
	handData, err := os.ReadFile("../../recon/testdata/recorded-filed-202604.json")
	if err != nil {
		t.Fatal(err)
	}
	hand, err := gstr1.ParseFiled(handData)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range recon.Compare(prepared, hand) {
		if f.Kind != recon.KindNote {
			t.Errorf("prepared and hand-checked differ: %+v", f)
		}
	}
	if p := value(d, "b2b|taxable"); p == nil || *p != 4500000 {
		t.Errorf("B2B taxable = %v", p)
	}
	if p := value(d, "b2cs|cgst"); p == nil || *p != 12500 {
		t.Errorf("B2CS central tax = %v", p)
	}
	if value(d, "hsn|taxable") != nil || d.Blanks != 2 {
		t.Errorf("HSN and documents issued must stay blank: %d blanks", d.Blanks)
	}
	for _, f := range d.Fields {
		if f.Key == "b2b|taxable" && len(f.Sources) != 3 {
			t.Errorf("B2B sources = %+v", f.Sources)
		}
	}
}

func TestGSTR3BFromBooksAndGSTR2B(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	e.sync(t)
	e.upload2B(t)
	d, err := e.s.Prepare(ctx, e.u, e.coID, "GSTR3B", gstin, "2026-04")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int64{
		"3.1|a|taxable": 5000000, "3.1|a|igst": 180000, "3.1|a|cgst": 327500, "3.1|a|sgst": 327500, "3.1|a|cess": 0,
		"3.1|b|taxable": 0, "3.1|c|taxable": 0,
		"4|A1|igst": 360050, "4|A4|cgst": 15000, "4|A5|igst": 180000, "4|A5|cgst": 270000, "4|D2|cgst": 9000,
	}
	for k, w := range want {
		if p := value(d, k); p == nil || *p != w {
			t.Errorf("%s = %v, want %d", k, p, w)
		}
	}
	// Blank until entered: reverse charge, 4(B); and what depends on them.
	for _, k := range []string{"3.1|d|igst", "4|B1|igst", "4|C|igst", "6.1|igst|payable"} {
		if value(d, k) != nil {
			t.Errorf("%s should be blank", k)
		}
	}
	if _, _, err := e.s.File(ctx, e.u, e.coID, d.ID); !errors.Is(err, prepare.ErrBlanks) {
		t.Errorf("file with blanks: err = %v", err)
	}
	// A field worked out from the books cannot be overwritten.
	if _, err := e.s.SetField(ctx, e.u, e.coID, d.ID, "3.1|a|igst", 1); !errors.Is(err, prepare.ErrNotBlank) {
		t.Errorf("overwrite: err = %v", err)
	}
	// Enter every blank as 0: the derived fields fill in and the file can be built.
	for _, f := range d.Fields {
		if f.Paise == nil && !f.Derived {
			if d, err = e.s.SetField(ctx, e.u, e.coID, d.ID, f.Key, 0); err != nil {
				t.Fatal(err)
			}
		}
	}
	if p := value(d, "4|C|igst"); p == nil || *p != 360050+180000 {
		t.Errorf("4(C) IGST = %v", p)
	}
	if p := value(d, "6.1|cgst|payable"); p == nil || *p != 327500 {
		t.Errorf("6.1 CGST payable = %v", p)
	}
	file, _, err := e.s.File(ctx, e.u, e.coID, d.ID)
	if err != nil {
		t.Fatal(err)
	}
	var js struct {
		RetPeriod string `json:"ret_period"`
		Sup       struct {
			Osup map[string]json.Number `json:"osup_det"`
		} `json:"sup_details"`
	}
	if err := json.Unmarshal(file, &js); err != nil || js.RetPeriod != "042026" || js.Sup.Osup["txval"] != "50000.00" {
		t.Errorf("GSTR-3B JSON = %s (%v)", file, err)
	}
	var entered int
	if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE entity = 'prepared_form_field'`).Scan(&entered); err != nil || entered == 0 {
		t.Errorf("hand entries audited: %d, %v", entered, err)
	}

	// Sent for review, the form cannot change.
	if _, err := e.s.SendForReview(ctx, e.u, e.coID, d.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.s.SetField(ctx, e.u, e.coID, d.ID, "4|B1|igst", 5); !errors.Is(err, prepare.ErrNotDraft) {
		t.Errorf("after review: err = %v", err)
	}
}

func TestGSTR3BWithoutGSTR2BLeavesITCBlank(t *testing.T) {
	e := setup(t)
	e.sync(t)
	d, err := e.s.Prepare(context.Background(), e.u, e.coID, "GSTR3B", gstin, "2026-04")
	if err != nil {
		t.Fatal(err)
	}
	if value(d, "4|A5|igst") != nil || len(d.Notes) == 0 {
		t.Errorf("4(A)(5) = %v, notes %v", value(d, "4|A5|igst"), d.Notes)
	}
}

func TestPMT06(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	e.sync(t)
	e.upload2B(t)
	d, err := e.s.Prepare(ctx, e.u, e.coID, "PMT06", gstin, "2026-04")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range d.Fields {
		if f.Paise == nil && !f.Derived {
			if d, err = e.s.SetField(ctx, e.u, e.coID, d.ID, f.Key, 0); err != nil {
				t.Fatal(err)
			}
		}
	}
	// CGST: 3,275.00 payable less 2,700 + 150 ITC.
	if p := value(d, "pmt06|cgst|due"); p == nil || *p != 327500-270000-15000 {
		t.Errorf("PMT-06 CGST = %v", p)
	}
	if _, _, err := e.s.File(ctx, e.u, e.coID, d.ID); !errors.Is(err, prepare.ErrNoFile) {
		t.Errorf("PMT-06 file: err = %v", err)
	}
}

func TestPrepareRefuses(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	if _, err := e.s.Prepare(ctx, e.u, e.coID, "GSTR1", gstin, "2026-04"); !errors.Is(err, prepare.ErrNoBooks) {
		t.Errorf("before a sync: err = %v", err)
	}
	for _, c := range []struct{ form, gstin, period string }{
		{"GSTR9", gstin, "2026-04"}, {"GSTR1", "29AABCK1234L1Z2", "2026-04"}, {"GSTR1", gstin, "April"},
	} {
		if _, err := e.s.Prepare(ctx, e.u, e.coID, c.form, c.gstin, c.period); !errors.Is(err, prepare.ErrBadRequest) {
			t.Errorf("%+v: err = %v", c, err)
		}
	}
	stranger := e.u
	stranger.FirmID++
	if _, err := e.s.List(ctx, stranger, e.coID); !errors.Is(err, companies.ErrNotFound) {
		t.Errorf("other firm: err = %v", err)
	}
}

func TestListShowsTheCurrentPreparation(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	e.sync(t)
	for range 2 {
		if _, err := e.s.Prepare(ctx, e.u, e.coID, "GSTR1", gstin, "2026-04"); err != nil {
			t.Fatal(err)
		}
	}
	list, err := e.s.List(ctx, e.u, e.coID)
	if err != nil || len(list) != 1 || list[0].Blanks != 2 || list[0].PreparedBy != "Test Trainee" {
		t.Errorf("List = %+v, %v", list, err)
	}
}
