package portal_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/companies"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/documents"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/portal"
)

// read3b returns the company's filed GSTR-3B read and the cells read from it.
func (e env) read3b(t *testing.T) (portal.Read, []portal.CheckedCell) {
	t.Helper()
	reads, err := e.portal.List(context.Background(), e.u, e.coID)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range reads {
		if r.Kind == portal.KindGSTR3B {
			var sum struct{ Cells []portal.CheckedCell }
			if err := json.Unmarshal(r.Summary, &sum); err != nil {
				t.Fatal(err)
			}
			return r, sum.Cells
		}
	}
	t.Fatal("no filed GSTR-3B read")
	return portal.Read{}, nil
}

func paise(n int64) *int64 { return &n }

// Each figure is recorded as read, corrected or typed; the change is audited.
func TestCheckingTheReadFigures(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	e.upload(t, "GST_FILED", "2026-04", "3b.pdf", "gstr3b/testdata/gstr3b-202604.pdf")
	r, cells := e.read3b(t)
	if r.Check != nil {
		t.Fatal("checked before anyone checked it")
	}
	cells[0].Paise = paise(*cells[0].Paise + 100) // corrected by Re 1
	c, err := e.portal.CheckGSTR3B(ctx, e.u, e.coID, r.ID, portal.CheckInput{Cells: cells})
	if err != nil {
		t.Fatal(err)
	}
	if c.Corrected != 1 || c.Typed != 0 || c.Read != len(cells)-1 || c.GSTIN != "27AAACS1234Q1Z5" || c.CheckedBy != "Test Trainee" {
		t.Errorf("check: %+v", c)
	}
	if n := e.count(t, `SELECT count(*) FROM audit_log WHERE entity = 'gstr3b_check' AND new_value::text LIKE '%corrected%'`); n != 1 {
		t.Errorf("%d audit entries", n)
	}
	// Every figure must be given.
	var verr documents.ValidationError
	if _, err := e.portal.CheckGSTR3B(ctx, e.u, e.coID, r.ID, portal.CheckInput{Cells: cells[1:]}); !errors.As(err, &verr) {
		t.Errorf("a figure missing: %v", err)
	}
	// Another firm cannot check it.
	other, err := auth.NewService(e.pool, time.Hour).CreateUser(ctx, "Other Firm", "x@other.test", "Other", auth.RoleCA, "a long test password")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.portal.CheckGSTR3B(ctx, other, e.coID, r.ID, portal.CheckInput{Cells: cells}); !errors.Is(err, companies.ErrNotFound) {
		t.Errorf("another firm: %v", err)
	}
}

// A PDF whose layout is not recognised is kept with blank figures, typed in by a person, who also
// says which GSTIN it is.
func TestAnUnrecognisedReturnIsTypedIn(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	e.upload(t, "GST_FILED", "2026-04", "3b.pdf", "gstr3b/testdata/not-gstr3b.pdf")
	r, cells := e.read3b(t)
	var sum struct{ NotRecognised string }
	_ = json.Unmarshal(r.Summary, &sum)
	if r.GSTIN != "" || sum.NotRecognised == "" || len(cells) < 60 || cells[0].Paise != nil || cells[0].Label == "" {
		t.Fatalf("read: gstin %q, reason %q, %d cells", r.GSTIN, sum.NotRecognised, len(cells))
	}
	cells[0].Paise = paise(5000000)
	var verr documents.ValidationError
	if _, err := e.portal.CheckGSTR3B(ctx, e.u, e.coID, r.ID, portal.CheckInput{GSTIN: "29AABCK1234L1Z2", Cells: cells}); !errors.As(err, &verr) || verr["gstin"] == "" {
		t.Errorf("a GSTIN not the company's: %v", err)
	}
	c, err := e.portal.CheckGSTR3B(ctx, e.u, e.coID, r.ID, portal.CheckInput{GSTIN: "27AAACS1234Q1Z5", Cells: cells})
	if err != nil {
		t.Fatal(err)
	}
	if c.Typed != 1 || c.Corrected != 0 || c.GSTIN != "27AAACS1234Q1Z5" {
		t.Errorf("check: %+v", c)
	}
}
