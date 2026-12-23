package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/companies"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/config"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/recon"
)

// login signs in the test CA and returns the session cookie.
func login(t *testing.T, h http.Handler) *http.Cookie {
	t.Helper()
	rec := do(h, http.MethodPost, "/api/login", `{"email":"ca@example.test","password":"`+password+`"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("login: %d %s", rec.Code, rec.Body)
	}
	return sessionCookie(t, rec)
}

func TestGSTR1FlowThroughTheAPI(t *testing.T) {
	h, pool := newServerWithPool(t, config.Config{SessionTTL: time.Hour})
	co, err := companies.NewService(pool).Create(context.Background(), "Test Firm", "Shree Test Traders Pvt Ltd",
		"AAACS1234Q", "27AAACS1234Q1Z5")
	if err != nil {
		t.Fatal(err)
	}
	c := login(t, h)
	base := "/api/companies/" + strconv.FormatInt(co.ID, 10)

	rec := do(h, http.MethodGet, "/api/companies", "", c)
	var list []companies.Company
	if err := json.NewDecoder(rec.Body).Decode(&list); err != nil || len(list) != 1 || list[0].ID != co.ID {
		t.Fatalf("companies: %d %v %+v", rec.Code, err, list)
	}

	if rec := do(h, http.MethodGet, base+"/findings", "", c); rec.Code != http.StatusNoContent {
		t.Errorf("findings before any run: %d, want 204", rec.Code)
	}

	rec = do(h, http.MethodPost, base+"/tally-pull", `{"from":"2026-05-01","to":"2026-05-31"}`, c)
	if rec.Code != http.StatusOK {
		t.Fatalf("tally pull: %d %s", rec.Code, rec.Body)
	}

	filed, err := os.ReadFile("../recon/testdata/filed-202605.json")
	if err != nil {
		t.Fatal(err)
	}
	if rec := do(h, http.MethodPost, base+"/filed-returns", string(filed), c); rec.Code != http.StatusOK {
		t.Fatalf("upload: %d %s", rec.Code, rec.Body)
	}

	rec = do(h, http.MethodPost, base+"/reconcile", `{"gstin":"27AAACS1234Q1Z5","period":"2026-05"}`, c)
	var res recon.RunResult
	if err := json.NewDecoder(rec.Body).Decode(&res); err != nil || rec.Code != http.StatusOK || res.Differences != 10 {
		t.Fatalf("reconcile: %d %v %+v", rec.Code, err, res)
	}

	rec = do(h, http.MethodGet, base+"/findings", "", c)
	var run recon.RunWithFindings
	if err := json.NewDecoder(rec.Body).Decode(&run); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("findings: %d %v", rec.Code, err)
	}
	if run.Period != "2026-05" || len(run.Findings) != 11 || run.Findings[0].BooksPaise == nil || *run.Findings[0].BooksPaise != 8000000 {
		t.Errorf("findings = %+v", run)
	}
}

func TestGSTR1APIErrors(t *testing.T) {
	h, pool := newServerWithPool(t, config.Config{SessionTTL: time.Hour})
	co, err := companies.NewService(pool).Create(context.Background(), "Test Firm", "Shree Test Traders Pvt Ltd",
		"AAACS1234Q", "27AAACS1234Q1Z5")
	if err != nil {
		t.Fatal(err)
	}
	c := login(t, h)
	base := "/api/companies/" + strconv.FormatInt(co.ID, 10)

	cases := []struct {
		name, method, path, body string
		want                     int
	}{
		{"no session", http.MethodGet, "/api/companies", "", http.StatusUnauthorized},
		{"unknown company", http.MethodGet, "/api/companies/999999/findings", "", http.StatusNotFound},
		{"company id not a number", http.MethodGet, "/api/companies/abc/findings", "", http.StatusNotFound},
		{"pull with bad date", http.MethodPost, base + "/tally-pull", `{"from":"01-05-2026","to":"2026-05-31"}`, http.StatusBadRequest},
		{"upload not GSTR-1", http.MethodPost, base + "/filed-returns", `{"hello":"world"}`, http.StatusBadRequest},
		{"upload another GSTIN", http.MethodPost, base + "/filed-returns", `{"gstin":"29AABCK1234L1Z2","fp":"052026"}`, http.StatusBadRequest},
		{"reconcile bad period", http.MethodPost, base + "/reconcile", `{"gstin":"27AAACS1234Q1Z5","period":"May"}`, http.StatusBadRequest},
		{"reconcile without upload", http.MethodPost, base + "/reconcile", `{"gstin":"27AAACS1234Q1Z5","period":"2026-05"}`, http.StatusConflict},
	}
	for _, tc := range cases {
		var rec = do(h, tc.method, tc.path, tc.body)
		if tc.name != "no session" {
			rec = do(h, tc.method, tc.path, tc.body, c)
		}
		if rec.Code != tc.want {
			t.Errorf("%s: status %d (%s), want %d", tc.name, rec.Code, rec.Body, tc.want)
		}
	}
}
