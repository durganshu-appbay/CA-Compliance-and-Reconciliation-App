package itr_test

import (
	"errors"
	"os"
	"testing"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/portal/itr"
)

func TestParseReadsTheComparedFigures(t *testing.T) {
	data, err := os.ReadFile("testdata/itr6-2027-books.json")
	if err != nil {
		t.Fatal(err)
	}
	r, err := itr.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	if r.AssessmentYear != "2027-28" || r.FY != "2026-27" || r.PAN != "AAACS1234Q" {
		t.Errorf("return = %+v", r)
	}
	if len(r.Rupees) != 4 {
		t.Errorf("figures = %v", r.Rupees)
	}
}

func TestParseTellsOtherITRsApart(t *testing.T) {
	if _, err := itr.Parse([]byte(`{"ITR":{"ITR5":{"Form_ITR5":{"FormName":"ITR-5"}}}}`)); !errors.Is(err, itr.ErrOtherForm) {
		t.Errorf("ITR-5: %v", err)
	}
}

func TestParseRefusesOtherFiles(t *testing.T) {
	for name, data := range map[string]string{
		"not JSON": "hello",
		"bad year": `{"ITR":{"ITR6":{"Form_ITR6":{"FormName":"ITR-6","AssessmentYear":"26"}}}}`,
		"GSTR-2B":  `{"data":{"gstin":"27AAACS1234Q1Z5"}}`,
	} {
		if _, err := itr.Parse([]byte(data)); !errors.Is(err, itr.ErrNotITR) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
