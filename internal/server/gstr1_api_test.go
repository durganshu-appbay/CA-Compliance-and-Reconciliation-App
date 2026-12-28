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
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tally"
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

	syncBooks(t, h, c, base)

	filed, err := os.ReadFile("../recon/testdata/recorded-filed-202605.json")
	if err != nil {
		t.Fatal(err)
	}
	if rec := do(h, http.MethodPost, base+"/filed-returns", string(filed), c); rec.Code != http.StatusOK {
		t.Fatalf("upload: %d %s", rec.Code, rec.Body)
	}

	rec = do(h, http.MethodPost, base+"/reconcile", `{"gstin":"27AAACS1234Q1Z5","period":"2026-05"}`, c)
	var res recon.RunResult
	if err := json.NewDecoder(rec.Body).Decode(&res); err != nil || rec.Code != http.StatusOK || res.Differences != 11 {
		t.Fatalf("reconcile: %d %v %+v", rec.Code, err, res)
	}

	rec = do(h, http.MethodGet, base+"/findings", "", c)
	var run recon.RunWithFindings
	if err := json.NewDecoder(rec.Body).Decode(&run); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("findings: %d %v", rec.Code, err)
	}
	if run.Period != "2026-05" || len(run.Findings) != 11 || run.Findings[0].BooksPaise == nil || *run.Findings[0].BooksPaise != 3000000 {
		t.Errorf("findings = %+v", run)
	}
}

// syncBooks links the fake Tally's company and runs a full sync of 2026-27 through the API.
func syncBooks(t *testing.T, h http.Handler, c *http.Cookie, base string) {
	t.Helper()
	rec := do(h, http.MethodGet, base+"/tally/companies", "", c)
	var open []struct{ Name, GUID string }
	if err := json.NewDecoder(rec.Body).Decode(&open); err != nil || rec.Code != http.StatusOK || len(open) != 1 {
		t.Fatalf("open companies: %d %v %+v", rec.Code, err, open)
	}
	if rec := do(h, http.MethodPost, base+"/tally/link", `{"guid":"`+open[0].GUID+`"}`, c); rec.Code != http.StatusOK {
		t.Fatalf("link: %d %s", rec.Code, rec.Body)
	}
	if rec := do(h, http.MethodPost, base+"/tally/sync", `{"fy":"2026-27","kind":"full"}`, c); rec.Code != http.StatusOK {
		t.Fatalf("sync: %d %s", rec.Code, rec.Body)
	}
}

func TestBooksThroughTheAPI(t *testing.T) {
	h, pool := newServerWithPool(t, config.Config{SessionTTL: time.Hour})
	co, err := companies.NewService(pool).Create(context.Background(), "Test Firm", "Test Softworks Pvt Ltd",
		"AAACS1234Q", "27AAACS1234Q1Z5")
	if err != nil {
		t.Fatal(err)
	}
	c := login(t, h)
	base := "/api/companies/" + strconv.FormatInt(co.ID, 10)
	syncBooks(t, h, c, base)

	rec := do(h, http.MethodGet, base+"/tally", "", c)
	var st tally.Status
	if err := json.NewDecoder(rec.Body).Decode(&st); err != nil || st.Link == nil || st.Link.TallyName != "Test Softworks Pvt Ltd" ||
		len(st.Syncs) != 1 || st.Syncs[0].Added != 19 || st.Syncs[0].StartedBy != "Test CA" {
		t.Errorf("status: %d %v %+v", rec.Code, err, st)
	}
	rec = do(h, http.MethodGet, base+"/books/trial-balance?fy=2026-27", "", c)
	var tb tally.TrialBalance
	if err := json.NewDecoder(rec.Body).Decode(&tb); err != nil || len(tb.Ledgers) != 22 || len(tb.Months) != 12 {
		t.Errorf("trial balance: %d %v %d ledgers", rec.Code, err, len(tb.Ledgers))
	}
	rec = do(h, http.MethodGet, base+"/books/bills?asOf=2026-05-31", "", c)
	var bills []tally.OpenBill
	if err := json.NewDecoder(rec.Body).Decode(&bills); err != nil || len(bills) != 6 {
		t.Errorf("bills: %d %v %+v", rec.Code, err, bills)
	}
	rec = do(h, http.MethodGet, base+"/books/ledgers", "", c)
	var lc struct{ Ledgers []tally.LedgerCategory }
	if err := json.NewDecoder(rec.Body).Decode(&lc); err != nil || len(lc.Ledgers) != 22 {
		t.Fatalf("ledgers: %d %v", rec.Code, err)
	}
	for _, l := range lc.Ledgers {
		if l.Name == "TDS Payable 194C" {
			if rec := do(h, http.MethodPut, base+"/books/ledgers/"+l.GUID+"/category", `{"category":"tds"}`, c); rec.Code != http.StatusNoContent {
				t.Errorf("set category: %d %s", rec.Code, rec.Body)
			}
		}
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
		{"sync a bad year", http.MethodPost, base + "/tally/sync", `{"fy":"2026","kind":"full"}`, http.StatusBadRequest},
		{"sync before linking", http.MethodPost, base + "/tally/sync", `{"fy":"2026-27","kind":"full"}`, http.StatusConflict},
		{"link a company not open", http.MethodPost, base + "/tally/link", `{"guid":"not-open"}`, http.StatusBadGateway},
		{"trial balance before linking", http.MethodGet, base + "/books/trial-balance?fy=2026-27", "", http.StatusConflict},
		{"bills without a date", http.MethodGet, base + "/books/bills", "", http.StatusBadRequest},
		{"category of an unknown ledger", http.MethodPut, base + "/books/ledgers/nope/category", `{"category":"tds"}`, http.StatusBadRequest},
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
