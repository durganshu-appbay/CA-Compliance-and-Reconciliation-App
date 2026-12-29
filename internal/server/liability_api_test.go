package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/companies"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/liability"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/config"
)

func TestLiabilitiesThroughTheAPI(t *testing.T) {
	h, pool := newServerWithPool(t, config.Config{SessionTTL: time.Hour})
	co, err := companies.NewService(pool).Create(context.Background(), "Test Firm", "Shree Test Traders Pvt Ltd",
		"AAACS1234Q", "27AAACS1234Q1Z5")
	if err != nil {
		t.Fatal(err)
	}
	c := login(t, h)
	base := "/api/companies/" + strconv.FormatInt(co.ID, 10)
	if rec := do(h, http.MethodGet, base+"/liabilities?fy=2026-27", "", c); rec.Code != http.StatusConflict {
		t.Errorf("before a sync: %d", rec.Code)
	}
	syncBooks(t, h, c, base)
	rec := do(h, http.MethodGet, base+"/liabilities?fy=2026-27&asOf=2026-06-30", "", c)
	var v liability.View
	if err := json.NewDecoder(rec.Body).Decode(&v); err != nil || rec.Code != http.StatusOK || v.AsOf != "2026-06-30" || len(v.Heads) == 0 {
		t.Errorf("ledger: %d %v %+v", rec.Code, err, v)
	}
	for _, tc := range []struct {
		path string
		want int
	}{
		{base + "/liabilities?fy=2026", http.StatusBadRequest},
		{base + "/liabilities?fy=2026-27&asOf=30-06-2026", http.StatusBadRequest},
		{"/api/companies/999999/liabilities?fy=2026-27", http.StatusNotFound},
	} {
		if rec := do(h, http.MethodGet, tc.path, "", c); rec.Code != tc.want {
			t.Errorf("%s: %d, want %d", tc.path, rec.Code, tc.want)
		}
	}
}
