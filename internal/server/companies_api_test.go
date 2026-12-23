package server_test

import (
	"encoding/json"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/companies"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/config"
)

func TestCompanyDetailsThroughTheAPI(t *testing.T) {
	h, _ := newServerWithPool(t, config.Config{SessionTTL: time.Hour})
	c := login(t, h)

	rec := do(h, http.MethodPost, "/api/companies", `{"legalName":"Shree Test Traders Pvt Ltd","pan":"AAACS1234Q","gstins":["27AAACS1234Q1Z5"]}`, c)
	var created companies.Company
	if err := json.NewDecoder(rec.Body).Decode(&created); err != nil || rec.Code != http.StatusCreated {
		t.Fatalf("create: %d %v", rec.Code, err)
	}
	path := "/api/companies/" + strconv.FormatInt(created.ID, 10)

	rec = do(h, http.MethodGet, path, "", c)
	var d companies.Details
	if err := json.NewDecoder(rec.Body).Decode(&d); err != nil || rec.Code != http.StatusOK || d.Version != 1 || len(d.Missing) == 0 {
		t.Fatalf("get: %d %v %+v", rec.Code, err, d)
	}

	d.TradeName = "Shree Test"
	d.RegisteredState = "27"
	body, _ := json.Marshal(d)
	rec = do(h, http.MethodPut, path, string(body), c)
	var saved companies.Details
	if err := json.NewDecoder(rec.Body).Decode(&saved); err != nil || rec.Code != http.StatusOK || saved.Version != 2 || saved.TradeName != "Shree Test" {
		t.Fatalf("put: %d %v %+v", rec.Code, err, saved)
	}

	// The same body again is now a stale version.
	if rec := do(h, http.MethodPut, path, string(body), c); rec.Code != http.StatusConflict {
		t.Errorf("stale put: %d, want 409", rec.Code)
	}

	saved.CIN = "nonsense"
	body, _ = json.Marshal(saved)
	rec = do(h, http.MethodPut, path, string(body), c)
	var verr struct{ Errors map[string]string }
	if err := json.NewDecoder(rec.Body).Decode(&verr); err != nil || rec.Code != http.StatusBadRequest || verr.Errors["cin"] == "" {
		t.Errorf("invalid put: %d %v %+v, want 400 with an error for cin", rec.Code, err, verr)
	}
}

func TestCreateCompanyRejectsBadInput(t *testing.T) {
	h, _ := newServerWithPool(t, config.Config{SessionTTL: time.Hour})
	c := login(t, h)
	rec := do(h, http.MethodPost, "/api/companies", `{"legalName":"","pan":"AAACS1234Q","gstins":["27AAACT1234Q1Z5"]}`, c)
	var verr struct{ Errors map[string]string }
	if err := json.NewDecoder(rec.Body).Decode(&verr); err != nil || rec.Code != http.StatusBadRequest ||
		verr.Errors["legalName"] == "" || verr.Errors["gstins.0"] == "" {
		t.Errorf("create: %d %v %+v", rec.Code, err, verr)
	}
}

func TestCreateCompanyRejectsADuplicatePAN(t *testing.T) {
	h, _ := newServerWithPool(t, config.Config{SessionTTL: time.Hour})
	c := login(t, h)
	body := `{"legalName":"Shree Test Traders Pvt Ltd","pan":"AAACS1234Q","gstins":[]}`
	if rec := do(h, http.MethodPost, "/api/companies", body, c); rec.Code != http.StatusCreated {
		t.Fatalf("first create: %d", rec.Code)
	}
	rec := do(h, http.MethodPost, "/api/companies", body, c)
	var verr struct{ Errors map[string]string }
	if err := json.NewDecoder(rec.Body).Decode(&verr); err != nil || rec.Code != http.StatusBadRequest ||
		verr.Errors["pan"] != "A company with this PAN already exists in your firm." {
		t.Errorf("second create: %d %v %+v, want 400 with an error for pan", rec.Code, err, verr)
	}
}

func TestCreateCompanyRejectsAGSTINListedTwice(t *testing.T) {
	h, _ := newServerWithPool(t, config.Config{SessionTTL: time.Hour})
	c := login(t, h)
	rec := do(h, http.MethodPost, "/api/companies", `{"legalName":"Shree Test Traders Pvt Ltd","pan":"AAACS1234Q","gstins":["27AAACS1234Q1Z5","27AAACS1234Q1Z5"]}`, c)
	var verr struct{ Errors map[string]string }
	if err := json.NewDecoder(rec.Body).Decode(&verr); err != nil || rec.Code != http.StatusBadRequest ||
		verr.Errors["gstins.1"] != "27AAACS1234Q1Z5 is listed twice" {
		t.Errorf("create: %d %v %+v, want 400 with an error for gstins.1", rec.Code, err, verr)
	}
}

func TestPickerLists(t *testing.T) {
	h, _ := newServerWithPool(t, config.Config{SessionTTL: time.Hour})
	c := login(t, h)

	var users []struct {
		ID   int64
		Name string
		Role string
	}
	rec := do(h, http.MethodGet, "/api/users", "", c)
	if err := json.NewDecoder(rec.Body).Decode(&users); err != nil || len(users) != 1 || users[0].Role != "ca" {
		t.Errorf("users: %d %v %+v", rec.Code, err, users)
	}

	var states []struct{ Code, Name string }
	rec = do(h, http.MethodGet, "/api/gst-states", "", c)
	if err := json.NewDecoder(rec.Body).Decode(&states); err != nil || len(states) < 30 {
		t.Errorf("states: %d %v, %d states", rec.Code, err, len(states))
	}

	if rec := do(h, http.MethodGet, "/api/companies/999999", "", c); rec.Code != http.StatusNotFound {
		t.Errorf("unknown company: %d, want 404", rec.Code)
	}
}
