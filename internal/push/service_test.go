package push_test

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/companies"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/documents"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/database/dbtest"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/portal"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/push"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/recon"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tally"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tally/tallytest"
)

const gstin = "27AAACS1234Q1Z5"

type env struct {
	ca, trainee auth.User
	co          companies.Company
	push        *push.Service
	recon       *recon.Service
	fake        *tallytest.Fake
}

// setup syncs the recorded test company before the push, and uploads a GSTR-2B that has the
// supplier's invoice PSC/102, which the books do not.
func setup(t *testing.T) env {
	t.Helper()
	ctx := context.Background()
	pool := dbtest.New(t)
	as := auth.NewService(pool, time.Hour)
	ca, err := as.CreateUser(ctx, "Test Firm", "ca@example.test", "Test CA", auth.RoleCA, "a long test password")
	if err != nil {
		t.Fatal(err)
	}
	trainee, err := as.CreateUser(ctx, "Test Firm", "trainee@example.test", "Test Trainee", auth.RoleTrainee, "a long test password")
	if err != nil {
		t.Fatal(err)
	}
	co, err := companies.NewService(pool).Create(ctx, "Test Firm", "Shree Test Traders Pvt Ltd", "AAACS1234Q", gstin)
	if err != nil {
		t.Fatal(err)
	}
	fake := tallytest.New()
	t.Cleanup(fake.Close)
	fake.SetState(tallytest.PrePush)
	ts := tally.NewService(pool, tally.NewClient(fake.URL))
	if _, err := ts.Link(ctx, trainee, co.ID, "6f6dba9d-b9fe-482f-b6bc-5e971f515371"); err != nil {
		t.Fatal(err)
	}
	if _, err := ts.Sync(ctx, trainee, co.ID, "2026-27", tally.Full); err != nil {
		t.Fatal(err)
	}
	store, err := documents.NewLocalStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	docs := documents.NewService(pool, store)
	docs.ReadWith(portal.NewService(pool))
	data, err := os.ReadFile("testdata/gstr2b-missing-202604.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := docs.Upload(ctx, trainee, co.ID, "GSTR2B", "2026-04", "2b.json", data); err != nil {
		t.Fatal(err)
	}
	rs := recon.NewService(pool)
	return env{ca: ca, trainee: trainee, co: co, push: push.NewService(pool, ts, rs), recon: rs, fake: fake}
}

// missingInvoice runs purchases against GSTR-2B and returns the finding for PSC/102.
func (e env) missingInvoice(t *testing.T) recon.StoredFinding {
	t.Helper()
	ctx := context.Background()
	if _, err := e.recon.Run(ctx, e.trainee, e.co.ID, "gstr2b", gstin, "2026-04"); err != nil {
		t.Fatal(err)
	}
	run, err := e.recon.Latest(ctx, e.trainee, e.co.ID, "gstr2b", gstin, "2026-04")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range run.Findings {
		if f.Kind == recon.KindITCNotInBooks && strings.Contains(f.Message, "PSC/102") {
			return f
		}
	}
	t.Fatalf("no finding for PSC/102: %+v", run.Findings)
	return recon.StoredFinding{}
}

// proposal is the missing purchase, as a person would enter it from the supplier's invoice.
func proposal(findingID int64) push.Proposal {
	return push.Proposal{FindingID: &findingID, Type: "Purchase", Date: "2026-04-02", Reference: "PSC/102",
		ReferenceDate: "2026-04-02", Party: "Paper Supplies Co", Narration: "Invoice in GSTR-2B, missing in the books",
		Lines: []push.Line{{Ledger: "Paper Supplies Co", Paise: 118000}, {Ledger: "Purchase 18%", Paise: -100000},
			{Ledger: "Input CGST", Paise: -9000}, {Ledger: "Input SGST", Paise: -9000}}}
}

// Plan 2.8: an approved adjustment is pushed to Tally, appears there, and the re-run closes the finding.
func TestApprovedEntryIsPushedConfirmedAndClosesTheFinding(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	f := e.missingInvoice(t)

	id, err := e.push.Propose(ctx, e.trainee, e.co.ID, proposal(f.ID))
	if err != nil {
		t.Fatal(err)
	}
	// Only the CA approves and pushes; nothing is sent before approval.
	if err := e.push.Approve(ctx, e.trainee, e.co.ID, id); !errors.Is(err, push.ErrCAOnly) {
		t.Errorf("trainee approve: %v", err)
	}
	if _, err := e.push.Push(ctx, e.ca, e.co.ID, id); !errors.Is(err, push.ErrState) {
		t.Errorf("push before approval: %v", err)
	}
	if err := e.push.Approve(ctx, e.ca, e.co.ID, id); err != nil {
		t.Fatal(err)
	}
	if _, err := e.push.Push(ctx, e.trainee, e.co.ID, id); !errors.Is(err, push.ErrCAOnly) {
		t.Errorf("trainee push: %v", err)
	}
	if n := len(e.fake.Imports()); n != 0 {
		t.Fatalf("%d imports before the CA pushed", n)
	}

	// The preview is exactly what is sent, with the tag in the narration.
	preview, err := e.push.Preview(ctx, e.ca, e.co.ID, id)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"<SVCURRENTCOMPANY>Test Softworks Pvt Ltd</SVCURRENTCOMPANY>", "<REFERENCE>PSC/102</REFERENCE>",
		"[" + push.Tag(id) + "]", "<PARTYGSTIN>27AAGFP2222B1ZT</PARTYGSTIN>", "<AMOUNT>-1000.00</AMOUNT>"} {
		if !strings.Contains(preview, want) {
			t.Errorf("preview lacks %s:\n%s", want, preview)
		}
	}

	e.fake.AfterImport(tallytest.Pushed)
	res, err := e.push.Push(ctx, e.ca, e.co.ID, id)
	if err != nil {
		t.Fatal(err)
	}
	if imports := e.fake.Imports(); len(imports) != 1 || string(imports[0]) != preview {
		t.Errorf("sent %d imports; the first differs from the preview: %v", len(imports), len(imports) == 1)
	}
	if !res.Confirmed || res.Status != "confirmed" || res.Sync == nil || res.Sync.Added != 1 {
		t.Errorf("result = %+v, sync %+v", res, res.Sync)
	}
	if !res.FindingClosed || res.Rerun == nil || res.Rerun.Differences != 0 {
		t.Errorf("finding closed %v, rerun %+v", res.FindingClosed, res.Rerun)
	}

	v, err := e.push.List(ctx, e.trainee, e.co.ID)
	if err != nil {
		t.Fatal(err)
	}
	got := v.Entries[0]
	if got.Status != "confirmed" || got.ApprovedBy != "Test CA" || got.VoucherGUID == "" || len(got.Log) != 1 || got.Log[0].Outcome != "created" {
		t.Errorf("entry = %+v", got)
	}
	// It is not sent twice.
	if _, err := e.push.Push(ctx, e.ca, e.co.ID, id); !errors.Is(err, push.ErrState) {
		t.Errorf("second push: %v", err)
	}
}

func TestRefusedPushIsLoggedAndCanBeTriedAgain(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	f := e.missingInvoice(t)
	id, err := e.push.Propose(ctx, e.ca, e.co.ID, proposal(f.ID))
	if err != nil {
		t.Fatal(err)
	}
	if err := e.push.Approve(ctx, e.ca, e.co.ID, id); err != nil {
		t.Fatal(err)
	}
	// The fake takes no imports unless told to: Tally answers with an error, which is shown.
	if _, err := e.push.Push(ctx, e.ca, e.co.ID, id); err == nil {
		t.Fatal("push succeeded")
	}
	v, _ := e.push.List(ctx, e.ca, e.co.ID)
	if got := v.Entries[0]; got.Status != "approved" || len(got.Log) != 1 || got.Log[0].Outcome != "failed" || got.Log[0].Reply == "" {
		t.Errorf("entry after a failed push = %+v", got)
	}
	e.fake.AfterImport(tallytest.Pushed)
	if res, err := e.push.Push(ctx, e.ca, e.co.ID, id); err != nil || !res.Confirmed {
		t.Errorf("retry = %+v, %v", res, err)
	}
}

func TestProposalsMustBalanceAndUseTallyLedgers(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	f := e.missingInvoice(t)
	cases := map[string]func(*push.Proposal){
		"unbalanced":      func(p *push.Proposal) { p.Lines[1].Paise = -99900 },
		"unknown ledger":  func(p *push.Proposal) { p.Lines[1].Ledger = "No Such Ledger" },
		"one line":        func(p *push.Proposal) { p.Lines = p.Lines[:1] },
		"party not in it": func(p *push.Proposal) { p.Party = "Delhi Hardware Ltd" },
		"bad type":        func(p *push.Proposal) { p.Type = "Memo" },
		"bad date":        func(p *push.Proposal) { p.Date = "02-04-2026" },
	}
	for name, change := range cases {
		p := proposal(f.ID)
		change(&p)
		if _, err := e.push.Propose(ctx, e.trainee, e.co.ID, p); !errors.Is(err, push.ErrBadRequest) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// A balanced entry on Tally's ledgers is accepted.
	if _, err := e.push.Propose(ctx, e.trainee, e.co.ID, proposal(f.ID)); err != nil {
		t.Errorf("good proposal: %v", err)
	}
}

func TestDiscardAndOtherFirms(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	f := e.missingInvoice(t)
	id, err := e.push.Propose(ctx, e.trainee, e.co.ID, proposal(f.ID))
	if err != nil {
		t.Fatal(err)
	}
	if err := e.push.Approve(ctx, e.ca, e.co.ID, id); err != nil {
		t.Fatal(err)
	}
	if err := e.push.Discard(ctx, e.trainee, e.co.ID, id); !errors.Is(err, push.ErrCAOnly) {
		t.Errorf("trainee discards an approved entry: %v", err)
	}
	if err := e.push.Discard(ctx, e.ca, e.co.ID, id); err != nil {
		t.Fatal(err)
	}
	if _, err := e.push.Push(ctx, e.ca, e.co.ID, id); !errors.Is(err, push.ErrState) {
		t.Errorf("push of a discarded entry: %v", err)
	}
	other := auth.User{ID: e.ca.ID, FirmID: e.ca.FirmID + 1000, Role: auth.RoleCA}
	if _, err := e.push.List(ctx, other, e.co.ID); !errors.Is(err, companies.ErrNotFound) {
		t.Errorf("other firm: %v", err)
	}
}
