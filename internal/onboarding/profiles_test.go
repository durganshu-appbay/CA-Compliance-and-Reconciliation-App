package onboarding_test

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/companies"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/onboarding"
)

// The five test company profiles of docs/plan.md 1.8. All invented. Expected results are
// worked out from the rules in migration 00006 and need a CA's confirmation.
type profile struct {
	name, pan string
	software  string            // accounting software: tally, other or none
	gstins    map[string]string // GSTIN -> filing frequency
	answers   map[string]string // question key -> JSON value (money as rupees text)
	forms     []string          // the forms that must apply, and no others
}

var profiles = []profile{
	{
		name: "Test Softworks Pvt Ltd (small IT services)", pan: "AAACW1001A", software: "tally",
		gstins: map[string]string{"27AAACW1001A1Z1": "monthly"},
		answers: map[string]string{
			"entity_type": `"private_limited"`, "small_company": `true`, "is_subsidiary": `false`, "has_subsidiaries": `false`,
			"sector": `"it_services"`, "supplies": `"services"`, "turnover_last_year": `"1,50,00,000"`, "paid_up_capital": `"10,00,000"`,
			"employees_total": `8`, "employees_low_wage": `2`, "employees_by_state": `[{"state": "27", "count": 8}]`, "pf_registered": `false`, "esic_registered": `false`, "msme_category": `"micro"`, "pt_lwf_states": `["27"]`, "contract_labour": `false`,
			"gst_registered": `true`, "gst_turnover_above_5cr": `false`, "exports": `false`, "common_costs_across_gstins": `false`,
			"payment_types": `["salary", "rent", "professionals"]`, "collects_tcs": `false`, "above_tax_audit_limit": `false`,
			"foreign_group_transactions": `false`, "pays_advance_tax": `true`, "pays_mat": `false`, "sft_transactions": `false`,
			"foreign_tax_paid": `false`, "meets_csr_thresholds": `false`, "cost_audit_sector": `false`,
			"mse_dues_over_45_days": `false`, "foreign_investment": `false`,
		},
		forms: []string{"ITR6", "AOC4", "ADT1", "DIR3KYC", "DPT3", "MGT7A", "ADVANCE_TAX", "GSTR1", "GSTR3B", "TDS_CHALLAN",
			"TDS_SALARY", "TDS_SALARY_CERT", "TDS_RESIDENT", "TDS_RESIDENT_CERT", "PT", "LWF", "LABOUR_ANNUAL"},
	},
	{
		name: "Test Labs Pvt Ltd (start-up)", pan: "AAACL2002B", software: "tally",
		gstins: map[string]string{"29AAACL2002B1Z2": "qrmp"},
		answers: map[string]string{
			"entity_type": `"private_limited"`, "small_company": `true`, "is_subsidiary": `false`, "has_subsidiaries": `false`,
			"dpiit_startup": `true`, "sector": `"it_services"`, "supplies": `"services"`, "turnover_last_year": `"40,00,000"`,
			"paid_up_capital": `"1,00,000"`, "employees_total": `3`, "employees_low_wage": `0`, "employees_by_state": `[{"state": "29", "count": 3}]`, "pf_registered": `false`, "esic_registered": `false`, "msme_category": `"none"`, "pt_lwf_states": `[]`,
			"contract_labour": `false`, "gst_registered": `true`, "gst_turnover_above_5cr": `false`, "exports": `false`,
			"common_costs_across_gstins": `false`, "payment_types": `["salary", "professionals"]`, "collects_tcs": `false`,
			"above_tax_audit_limit": `false`, "foreign_group_transactions": `false`, "pays_advance_tax": `false`,
			"pays_mat": `false`, "sft_transactions": `false`, "foreign_tax_paid": `false`, "meets_csr_thresholds": `false`,
			"cost_audit_sector": `false`, "mse_dues_over_45_days": `false`, "foreign_investment": `true`,
		},
		forms: []string{"ITR6", "AOC4", "ADT1", "DIR3KYC", "DPT3", "MGT7A", "FLA", "GSTR1", "GSTR3B", "PMT06", "TDS_CHALLAN",
			"TDS_SALARY", "TDS_SALARY_CERT", "TDS_RESIDENT", "TDS_RESIDENT_CERT", "LABOUR_ANNUAL"},
	},
	{
		name: "Test Castings Pvt Ltd (manufacturer)", pan: "AAACC3003C", software: "tally",
		gstins: map[string]string{"24AAACC3003C1Z3": "monthly"},
		answers: map[string]string{
			"entity_type": `"private_limited"`, "small_company": `false`, "is_subsidiary": `false`, "has_subsidiaries": `false`,
			"sector": `"manufacturing"`, "supplies": `"goods"`, "holds_stock": `true`, "job_work": `true`,
			"turnover_last_year": `"60,00,00,000"`, "paid_up_capital": `"6,00,00,000"`, "employees_total": `120`, "employees_by_state": `[{"state": "24", "count": 120}]`, "pf_registered": `true`, "esic_registered": `true`, "msme_category": `"medium"`,
			"employees_low_wage": `40`, "pt_lwf_states": `["24"]`, "contract_labour": `true`, "gst_registered": `true`,
			"gst_turnover_above_5cr": `true`, "exports": `true`, "has_lut": `true`, "common_costs_across_gstins": `false`,
			"payment_types": `["salary", "rent", "contractors", "interest"]`, "collects_tcs": `false`,
			"above_tax_audit_limit": `true`, "foreign_group_transactions": `false`, "pays_advance_tax": `true`,
			"pays_mat": `false`, "sft_transactions": `false`, "foreign_tax_paid": `false`, "meets_csr_thresholds": `true`,
			"cost_audit_sector": `true`, "mse_dues_over_45_days": `true`, "foreign_investment": `false`,
		},
		forms: []string{"ITR6", "AOC4", "ADT1", "DIR3KYC", "DPT3", "MGT7", "ADVANCE_TAX", "MGT8", "AOC4_XBRL", "CSR2",
			"CRA2", "CRA4", "MSME1", "GSTR1", "GSTR3B", "GSTR9", "EINVOICE", "GSTR9C", "LUT", "ITC04", "TDS_CHALLAN",
			"TDS_SALARY", "TDS_SALARY_CERT", "TDS_RESIDENT", "TDS_RESIDENT_CERT", "TAX_AUDIT", "EPF_ECR", "ESIC", "PT",
			"LWF", "LABOUR_ANNUAL", "POSH", "CONTRACT_LABOUR"},
	},
	{
		name: "Test Industries Ltd (large, multi-state)", pan: "AAACI4004D", software: "other",
		gstins: map[string]string{"27AAACI4004D1Z4": "monthly", "29AAACI4004D1Z4": "monthly", "33AAACI4004D1Z4": "monthly"},
		answers: map[string]string{
			"entity_type": `"public_limited"`, "small_company": `false`, "is_subsidiary": `false`, "has_subsidiaries": `true`,
			"sector": `"manufacturing"`, "supplies": `"both"`, "holds_stock": `true`, "job_work": `false`,
			"turnover_last_year": `"500,00,00,000"`, "paid_up_capital": `"50,00,00,000"`, "employees_total": `2000`, "employees_by_state": `[{"state": "27", "count": 1200}, {"state": "29", "count": 500}, {"state": "33", "count": 300}]`, "pf_registered": `true`, "esic_registered": `true`, "msme_category": `"none"`,
			"employees_low_wage": `300`, "pt_lwf_states": `["27", "29", "33"]`, "contract_labour": `true`,
			"gst_registered": `true`, "gst_turnover_above_5cr": `true`, "exports": `true`, "has_lut": `true`,
			"common_costs_across_gstins": `true`,
			"payment_types":              `["salary", "rent", "contractors", "professionals", "commission", "interest", "non_residents"]`,
			"collects_tcs":               `true`, "above_tax_audit_limit": `true`, "foreign_group_transactions": `true`,
			"pays_advance_tax": `true`, "pays_mat": `true`, "sft_transactions": `true`, "foreign_tax_paid": `true`,
			"meets_csr_thresholds": `true`, "cost_audit_sector": `false`, "mse_dues_over_45_days": `false`,
			"foreign_investment": `true`,
		},
		forms: []string{"ITR6", "AOC4", "ADT1", "DIR3KYC", "DPT3", "MGT7", "ADVANCE_TAX", "MGT8", "AOC4_XBRL", "AOC4_CFS",
			"CSR2", "FLA", "GSTR1", "GSTR3B", "GSTR9", "EINVOICE", "GSTR9C", "LUT", "GSTR6", "TDS_CHALLAN", "TDS_SALARY",
			"TDS_SALARY_CERT", "TDS_RESIDENT", "TDS_RESIDENT_CERT", "TDS_NONRESIDENT", "NONRESIDENT_REMIT", "TCS",
			"TAX_AUDIT", "TP_REPORT", "MAT_REPORT", "SFT", "FOREIGN_TAX_CREDIT", "EPF_ECR", "ESIC", "PT", "LWF",
			"LABOUR_ANNUAL", "POSH", "CONTRACT_LABOUR"},
	},
	{
		name: "Test Care Clinics LLP (healthcare)", pan: "AAAFT5005E", software: "none",
		answers: map[string]string{
			"entity_type": `"llp"`, "sector": `"healthcare"`, "supplies": `"services"`, "turnover_last_year": `"3,00,00,000"`,
			"employees_total": `25`, "employees_low_wage": `12`, "employees_by_state": `[{"state": "27", "count": 25}]`, "pf_registered": `true`, "esic_registered": `true`, "msme_category": `"small"`, "pt_lwf_states": `["27"]`, "contract_labour": `false`,
			"gst_registered": `false`, "exports": `false`, "payment_types": `["salary", "rent", "professionals"]`,
			"collects_tcs": `false`, "above_tax_audit_limit": `true`, "foreign_group_transactions": `false`,
			"pays_advance_tax": `true`, "pays_mat": `false`, "sft_transactions": `false`, "foreign_tax_paid": `false`,
		},
		forms: []string{"ADVANCE_TAX", "TDS_CHALLAN", "TDS_SALARY", "TDS_SALARY_CERT", "TDS_RESIDENT", "TDS_RESIDENT_CERT",
			"TAX_AUDIT", "EPF_ECR", "ESIC", "PT", "LWF", "LABOUR_ANNUAL", "POSH"},
	},
}

// onboardProfile creates the company with its GSTINs and frequencies, and saves its answers.
func onboardProfile(t *testing.T, f fixture, p profile) int64 {
	t.Helper()
	ctx := context.Background()
	cs := companies.NewService(f.pool)
	var gs []string
	for g := range p.gstins {
		gs = append(gs, g)
	}
	c, err := cs.CreateInFirm(ctx, f.u, p.name, p.pan, gs)
	if err != nil {
		t.Fatalf("%s: %v", p.name, err)
	}
	d, err := cs.GetDetails(ctx, f.u, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	d.AccountingSoftware = p.software
	for i := range d.GSTINs {
		d.GSTINs[i].FilingFrequency = p.gstins[d.GSTINs[i].GSTIN]
		d.GSTINs[i].RegistrationType = "regular"
	}
	if _, err := cs.Update(ctx, f.u, d); err != nil {
		t.Fatalf("%s: %v", p.name, err)
	}
	changes := map[string]json.RawMessage{}
	for k, v := range p.answers {
		changes[k] = json.RawMessage(v)
	}
	if _, err := f.s.Save(ctx, f.u, c.ID, changes); err != nil {
		t.Fatalf("%s: %v", p.name, err)
	}
	return c.ID
}

func TestProfilesGetTheirForms(t *testing.T) {
	f := newFixture(t)
	asOf := time.Date(2026, 9, 15, 0, 0, 0, 0, time.UTC)
	for _, p := range profiles {
		id := onboardProfile(t, f, p)
		v, err := f.s.Forms(context.Background(), f.u, id, asOf)
		if err != nil {
			t.Fatal(err)
		}
		var applies []string
		for _, fr := range v.Forms {
			if fr.Status != onboarding.Applies {
				t.Errorf("%s: %s is %s, waiting for %q; every relevant question is answered", p.name, fr.Code, fr.Status, fr.WaitingFor)
				continue
			}
			if !fr.NeedsCACheck {
				t.Errorf("%s: %s should need a CA check until the rules are confirmed", p.name, fr.Code)
			}
			applies = append(applies, fr.Code)
		}
		want := slices.Clone(p.forms)
		slices.Sort(applies)
		slices.Sort(want)
		if !slices.Equal(applies, want) {
			t.Errorf("%s:\n got  %v\n want %v", p.name, applies, want)
		}
		if v.NotApplicable+len(v.Forms) != 45 {
			t.Errorf("%s: %d applicable + %d not = %d, want the 45 catalogue forms", p.name, len(v.Forms), v.NotApplicable, len(v.Forms)+v.NotApplicable)
		}
	}
}

func TestANewCompanyCannotDecideAndSaysWhy(t *testing.T) {
	f := newFixture(t)
	v, err := f.s.Forms(context.Background(), f.u, f.compID, time.Date(2026, 9, 15, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	var itr6 *onboarding.FormResult
	for i := range v.Forms {
		if v.Forms[i].Status != onboarding.CannotDecide {
			t.Errorf("%s is %s with no answers", v.Forms[i].Code, v.Forms[i].Status)
		}
		if v.Forms[i].Code == "ITR6" {
			itr6 = &v.Forms[i]
		}
	}
	if itr6 == nil || !slices.Contains(itr6.WaitingFor, "Answer: What type of entity is it?") {
		t.Errorf("ITR-6 should wait for the entity type: %+v", itr6)
	}
}
