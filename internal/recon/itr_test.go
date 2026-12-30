package recon_test

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/annual"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/recon"
)

// The ITR-6 against the trial balance of the year (plan 2.6). Invented returns: one with the
// books' figures, one with revenue and total assets planted to differ.
func TestITR6AgainstTheTrialBalance(t *testing.T) {
	ctx := context.Background()
	e := setup(t)
	e.syncBooks(t)
	if _, err := e.recon.Run(ctx, e.user, e.co.ID, "itr6", gstin, "2026-04"); !errors.Is(err, recon.ErrNoITR) {
		t.Fatalf("without a return: %v", err)
	}

	clean := e.uploadDoc(t, "ITR_FILED", "2026-27", "itr6.json", "../portal/itr/testdata/itr6-2027-books.json")
	res, err := e.recon.Run(ctx, e.user, e.co.ID, "itr6", gstin, "2026-04")
	if err != nil {
		t.Fatal(err)
	}
	if res.Differences != 0 {
		run, _ := e.recon.Latest(ctx, e.user, e.co.ID, "itr6", gstin, "2026-04")
		t.Fatalf("clean return: %+v %+v", res, run.Findings)
	}

	data := mustRead(t, "../portal/itr/testdata/itr6-2027-planted.json")
	if _, err := e.docs.Replace(ctx, e.user, e.co.ID, clean.ID, "itr6-planted.json", data); err != nil {
		t.Fatal(err)
	}
	if res, err = e.recon.Run(ctx, e.user, e.co.ID, "itr6", gstin, "2026-04"); err != nil || res.Differences != 2 {
		t.Fatalf("planted = %+v, %v", res, err)
	}
	run, _ := e.recon.Latest(ctx, e.user, e.co.ID, "itr6", gstin, "2026-04")
	got := map[string]string{}
	for _, f := range run.Findings {
		if f.Kind != annual.KindITRDiffers {
			t.Errorf("kind %s", f.Kind)
		}
		got[f.Field] = f.Message
	}
	if got["revenue_from_operations"] != "Revenue from operations in the ITR differs by 1,000.00 from the books." ||
		got["total_assets"] != "Total assets in the ITR differs by 500.00 from the books." {
		t.Errorf("findings = %v", got)
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
