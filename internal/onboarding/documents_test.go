package onboarding_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/onboarding"
)

// Expected document lists of the five profiles (plan 1.6, 1.8), worked out from migration 00008.
// All are onboarded in September, mid-year, so all need an opening trial balance.
var profileDocuments = [][]string{
	{ // small IT services, Tally: nothing "only if not in Tally"
		"PAN", "CIN_CERT", "MOA_AOA", "TAN", "GST_CERTS", "DIRECTOR_KYC", "BANK_DETAILS", "SHAREHOLDING", "AUDITED_FS",
		"LAST_ITR", "ITR_FILED", "ANNUAL_FILED", "OPENING_TB", "PT_LWF_REG", "UDYAM", "GST_FILED", "GSTR2B", "FORM168_AIS", "CUSTOMER_TDS",
		"FIXED_ASSETS", "RELATED_PARTIES", "MINUTES",
	},
	{ // start-up, Tally, not an MSME, no PT or LWF
		"PAN", "CIN_CERT", "MOA_AOA", "TAN", "GST_CERTS", "DIRECTOR_KYC", "BANK_DETAILS", "SHAREHOLDING", "AUDITED_FS",
		"LAST_ITR", "ITR_FILED", "ANNUAL_FILED", "OPENING_TB", "GST_FILED", "GSTR2B", "FORM168_AIS", "CUSTOMER_TDS", "FIXED_ASSETS",
		"RELATED_PARTIES", "MINUTES",
	},
	{ // manufacturer, Tally, exports with an LUT, holds stock
		"PAN", "CIN_CERT", "MOA_AOA", "TAN", "GST_CERTS", "DIRECTOR_KYC", "BANK_DETAILS", "SHAREHOLDING", "AUDITED_FS",
		"LAST_ITR", "ITR_FILED", "ANNUAL_FILED", "TAX_AUDIT_REPORT", "OPENING_TB", "PF_REG", "ESIC_REG", "PT_LWF_REG", "UDYAM", "LUT_DOC",
		"GST_FILED", "GSTR2B", "FORM168_AIS", "CUSTOMER_TDS", "FIXED_ASSETS", "STOCK_STATEMENT", "RELATED_PARTIES",
		"MINUTES", "EINVOICE_EWAY", "CONTRACTOR_RECORDS", "CSR_RECORDS",
	},
	{ // large multi-state company on an ERP: monthly documents and every extra
		"PAN", "CIN_CERT", "MOA_AOA", "TAN", "GST_CERTS", "DIRECTOR_KYC", "BANK_DETAILS", "SHAREHOLDING", "AUDITED_FS",
		"LAST_ITR", "ITR_FILED", "ANNUAL_FILED", "TAX_AUDIT_REPORT", "OPENING_TB", "PF_REG", "ESIC_REG", "PT_LWF_REG", "LUT_DOC",
		"BANK_STATEMENTS", "SALES_INVOICES", "PURCHASE_BILLS", "SALARY_REGISTER", "TAX_CHALLANS", "GST_FILED", "GSTR2B",
		"FORM168_AIS", "CUSTOMER_TDS", "FIXED_ASSETS", "STOCK_STATEMENT", "RELATED_PARTIES", "MINUTES",
		"ERP_EXPORTS", "PER_GSTIN_DATA", "EINVOICE_EWAY", "STATE_PAYROLL", "CONTRACTOR_RECORDS", "TP_DOCS",
		"SUBSIDIARY_FS", "CSR_RECORDS",
	},
	{ // healthcare LLP with no accounting software and no GST
		"PAN", "TAN", "BANK_DETAILS", "AUDITED_FS", "LAST_ITR", "ITR_FILED", "ANNUAL_FILED", "TAX_AUDIT_REPORT", "OPENING_TB", "PF_REG", "ESIC_REG",
		"PT_LWF_REG", "UDYAM", "BANK_STATEMENTS", "SALES_INVOICES", "PURCHASE_BILLS", "SALARY_REGISTER",
		"TAX_CHALLANS", "FORM168_AIS", "CUSTOMER_TDS", "FIXED_ASSETS", "RELATED_PARTIES",
	},
}

func TestProfilesGetTheirDocuments(t *testing.T) {
	f := newFixture(t)
	for i, p := range profiles {
		id := onboardedOnSep15(t, f, p)
		v, err := f.s.Documents(context.Background(), f.u, id)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, d := range v.Documents {
			if d.Status != onboarding.Applies {
				t.Errorf("%s: %s is %s, waiting for %q", p.name, d.Code, d.Status, d.WaitingFor)
				continue
			}
			got = append(got, d.Code)
		}
		want := slices.Clone(profileDocuments[i])
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%s:\n got  %v\n want %v", p.name, got, want)
		}
		// 42: with TDS_CSI and ESIC_TEMPLATE, uploaded on the TDS and Payroll tabs and never asked for.
		if len(v.Documents)+v.NotNeeded != 42 {
			t.Errorf("%s: %d + %d documents, want the 42 in the list", p.name, len(v.Documents), v.NotNeeded)
		}
	}
}

func TestNotInTallyDocumentsWaitForTheSoftware(t *testing.T) {
	f := newFixture(t) // its company has no accounting software entered
	v, err := f.s.Documents(context.Background(), f.u, f.compID)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range v.Documents {
		if d.Code == "BANK_STATEMENTS" {
			if d.Status != onboarding.CannotDecide || !slices.Contains(d.WaitingFor, "Company details: the accounting software") {
				t.Errorf("bank statements without the software: %+v", d)
			}
			return
		}
	}
	t.Error("bank statements are missing from the list")
}

func TestAlwaysNeededDocuments(t *testing.T) {
	f := newFixture(t)
	v, _ := f.s.Documents(context.Background(), f.u, f.compID)
	for _, code := range []string{"PAN", "BANK_DETAILS", "FORM168_AIS"} {
		if !slices.ContainsFunc(v.Documents, func(d onboarding.DocumentResult) bool {
			return d.Code == code && d.Status == onboarding.Applies && d.NeedsCACheck
		}) {
			t.Errorf("%s should always be needed, and need a CA check", code)
		}
	}
	for _, d := range v.Documents {
		if d.Status == onboarding.Applies && strings.Contains(strings.Join(d.WaitingFor, ""), "Answer") {
			t.Errorf("%s applies but is waiting for %q", d.Code, d.WaitingFor)
		}
	}
}
