package server_test

import (
	"encoding/json"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/companies"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/onboarding"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/config"
)

func TestOnboardingThroughTheAPI(t *testing.T) {
	h, _ := newServerWithPool(t, config.Config{SessionTTL: time.Hour})
	c := login(t, h)
	rec := do(h, http.MethodPost, "/api/companies", `{"legalName":"Shree Test Traders Pvt Ltd","pan":"AAACS1234Q","gstins":[]}`, c)
	var co companies.Company
	if err := json.NewDecoder(rec.Body).Decode(&co); err != nil {
		t.Fatal(err)
	}
	path := "/api/companies/" + strconv.FormatInt(co.ID, 10) + "/onboarding"

	rec = do(h, http.MethodGet, path, "", c)
	var v onboarding.View
	if err := json.NewDecoder(rec.Body).Decode(&v); err != nil || rec.Code != http.StatusOK || v.Total == 0 {
		t.Fatalf("get: %d %v %+v", rec.Code, err, v)
	}
	before := v.Total

	// The preview shows follow-up questions for unsaved answers, and saves nothing.
	rec = do(h, http.MethodPost, path+"/preview", `{"answers":{"entity_type":"private_limited"}}`, c)
	if err := json.NewDecoder(rec.Body).Decode(&v); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("preview: %d %v", rec.Code, err)
	}
	if v.Answered != 0 || v.Total <= before {
		t.Errorf("preview: %d of %d (before %d); more questions should show, none answered", v.Answered, v.Total, before)
	}

	rec = do(h, http.MethodPatch, path, `{"answers":{"entity_type":"private_limited","turnover_last_year":"2,50,00,000"}}`, c)
	if err := json.NewDecoder(rec.Body).Decode(&v); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("patch: %d %v", rec.Code, err)
	}
	if v.Answered != 2 || v.Total <= before {
		t.Errorf("after answering: %d of %d (before %d); more questions should show", v.Answered, v.Total, before)
	}

	rec = do(h, http.MethodPatch, path, `{"answers":{"employees_total":-3}}`, c)
	var verr struct{ Errors map[string]string }
	if err := json.NewDecoder(rec.Body).Decode(&verr); err != nil || rec.Code != http.StatusBadRequest || verr.Errors["employees_total"] == "" {
		t.Errorf("invalid patch: %d %v %+v", rec.Code, err, verr)
	}
}

func TestFormsThroughTheAPI(t *testing.T) {
	h, _ := newServerWithPool(t, config.Config{SessionTTL: time.Hour})
	c := login(t, h)
	rec := do(h, http.MethodPost, "/api/companies", `{"legalName":"Test Care Clinics LLP","pan":"AAAFT5005E","gstins":[]}`, c)
	var co companies.Company
	if err := json.NewDecoder(rec.Body).Decode(&co); err != nil {
		t.Fatal(err)
	}
	base := "/api/companies/" + strconv.FormatInt(co.ID, 10)
	if rec := do(h, http.MethodPatch, base+"/onboarding", `{"answers":{"entity_type":"llp","pays_advance_tax":true}}`, c); rec.Code != http.StatusOK {
		t.Fatalf("answers: %d %s", rec.Code, rec.Body)
	}
	rec = do(h, http.MethodGet, base+"/forms", "", c)
	var v onboarding.FormsView
	if err := json.NewDecoder(rec.Body).Decode(&v); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("forms: %d %v", rec.Code, err)
	}
	status := map[string]string{}
	for _, f := range v.Forms {
		status[f.Code] = f.Status
	}
	if status["ADVANCE_TAX"] != onboarding.Applies || status["ITR6"] != "" || status["GSTR1"] != onboarding.CannotDecide {
		t.Errorf("forms for an LLP paying advance tax, GST not answered: %v", status)
	}
}

func TestCalendarAndFilingsThroughTheAPI(t *testing.T) {
	h, _ := newServerWithPool(t, config.Config{SessionTTL: time.Hour})
	c := login(t, h)
	rec := do(h, http.MethodPost, "/api/companies", `{"legalName":"Test Care Clinics LLP","pan":"AAAFT5005E","gstins":[]}`, c)
	var co companies.Company
	if err := json.NewDecoder(rec.Body).Decode(&co); err != nil {
		t.Fatal(err)
	}
	base := "/api/companies/" + strconv.FormatInt(co.ID, 10)
	if rec := do(h, http.MethodPatch, base+"/onboarding", `{"answers":{"entity_type":"llp","payment_types":["rent"]}}`, c); rec.Code != http.StatusOK {
		t.Fatalf("answers: %d %s", rec.Code, rec.Body)
	}
	rec = do(h, http.MethodGet, base+"/calendar", "", c)
	var v onboarding.CalendarView
	if err := json.NewDecoder(rec.Body).Decode(&v); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("calendar: %d %v", rec.Code, err)
	}
	var challan *onboarding.CalendarEntry
	for i, e := range v.Entries {
		if e.FormCode == "TDS_CHALLAN" && e.Status != onboarding.StatusFiled {
			challan = &v.Entries[i]
			break
		}
	}
	if challan == nil {
		t.Fatalf("no TDS challan in the calendar: %+v", v.Entries)
	}
	body := `{"formCode":"TDS_CHALLAN","scope":"","periodStart":"` + challan.PeriodStart + `","ackNo":"CIN-TEST-1","filedOn":"` + v.AsOf + `"}`
	if rec := do(h, http.MethodPost, base+"/filings", body, c); rec.Code != http.StatusNoContent {
		t.Fatalf("record filing: %d %s", rec.Code, rec.Body)
	}
	if rec := do(h, http.MethodPost, base+"/filings", body, c); rec.Code != http.StatusBadRequest {
		t.Errorf("the same period again: %d, want 400", rec.Code)
	}
}

func TestDocumentsThroughTheAPI(t *testing.T) {
	h, _ := newServerWithPool(t, config.Config{SessionTTL: time.Hour})
	c := login(t, h)
	rec := do(h, http.MethodPost, "/api/companies", `{"legalName":"Test Care Clinics LLP","pan":"AAAFT5005E","gstins":[]}`, c)
	var co companies.Company
	if err := json.NewDecoder(rec.Body).Decode(&co); err != nil {
		t.Fatal(err)
	}
	rec = do(h, http.MethodGet, "/api/companies/"+strconv.FormatInt(co.ID, 10)+"/documents", "", c)
	var v onboarding.DocumentsView
	if err := json.NewDecoder(rec.Body).Decode(&v); err != nil || rec.Code != http.StatusOK || len(v.Documents) == 0 {
		t.Fatalf("documents: %d %v %+v", rec.Code, err, v)
	}
	if v.Documents[0].Code != "PAN" || v.Documents[0].Status != onboarding.Applies {
		t.Errorf("first document: %+v, want PAN, needed", v.Documents[0])
	}
}
