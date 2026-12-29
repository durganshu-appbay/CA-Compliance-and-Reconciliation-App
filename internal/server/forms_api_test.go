package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/companies"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/forms/prepare"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/config"
)

func TestPreparedFormsThroughTheAPI(t *testing.T) {
	h, pool := newServerWithPool(t, config.Config{SessionTTL: time.Hour})
	co, err := companies.NewService(pool).Create(context.Background(), "Test Firm", "Shree Test Traders Pvt Ltd",
		"AAACS1234Q", "27AAACS1234Q1Z5")
	if err != nil {
		t.Fatal(err)
	}
	c := login(t, h)
	base := "/api/companies/" + strconv.FormatInt(co.ID, 10)

	if rec := do(h, http.MethodPost, base+"/prepared-forms", `{"form":"GSTR1","gstin":"27AAACS1234Q1Z5","period":"2026-04"}`, c); rec.Code != http.StatusConflict {
		t.Errorf("before a sync: %d %s", rec.Code, rec.Body)
	}
	syncBooks(t, h, c, base)

	rec := do(h, http.MethodPost, base+"/prepared-forms", `{"form":"GSTR1","gstin":"27AAACS1234Q1Z5","period":"2026-04"}`, c)
	var d prepare.Detail
	if err := json.NewDecoder(rec.Body).Decode(&d); err != nil || rec.Code != http.StatusOK || d.Blanks != 2 {
		t.Fatalf("prepare: %d %v %+v", rec.Code, err, d.Summary)
	}
	form := base + "/prepared-forms/" + strconv.FormatInt(d.ID, 10)

	rec = do(h, http.MethodPost, form+"/fields", `{"key":"doc_issue|count","paise":0}`, c)
	if err := json.NewDecoder(rec.Body).Decode(&d); err != nil || rec.Code != http.StatusOK || d.Blanks != 1 {
		t.Errorf("enter a blank: %d %v %d blanks", rec.Code, err, d.Blanks)
	}
	if rec := do(h, http.MethodPost, form+"/fields", `{"key":"b2b|taxable","paise":1}`, c); rec.Code != http.StatusBadRequest {
		t.Errorf("overwrite a books figure: %d", rec.Code)
	}

	rec = do(h, http.MethodGet, form+"/file", "", c)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Disposition"), "GSTR1-27AAACS1234Q1Z5-2026-04.json") ||
		!strings.Contains(rec.Body.String(), `"fp": "042026"`) {
		t.Errorf("file: %d %v %s", rec.Code, rec.Header(), rec.Body)
	}

	rec = do(h, http.MethodGet, base+"/prepared-forms", "", c)
	var list []prepare.Summary
	if err := json.NewDecoder(rec.Body).Decode(&list); err != nil || len(list) != 1 || list[0].Form != "GSTR1" {
		t.Errorf("list: %v %+v", err, list)
	}
	if rec := do(h, http.MethodPost, form+"/review", "{}", c); rec.Code != http.StatusOK {
		t.Errorf("review: %d %s", rec.Code, rec.Body)
	}
	if rec := do(h, http.MethodPost, form+"/review", "{}", c); rec.Code != http.StatusConflict {
		t.Errorf("review twice: %d", rec.Code)
	}

	for _, tc := range []struct {
		name, method, path, body string
		want                     int
	}{
		{"unknown form", http.MethodPost, base + "/prepared-forms", `{"form":"GSTR9","gstin":"27AAACS1234Q1Z5","period":"2026-04"}`, http.StatusBadRequest},
		{"PMT-06 has no file", http.MethodGet, "", "", http.StatusConflict},
		{"unknown prepared form", http.MethodGet, base + "/prepared-forms/999999", "", http.StatusNotFound},
	} {
		path := tc.path
		if path == "" {
			r := do(h, http.MethodPost, base+"/prepared-forms", `{"form":"PMT06","gstin":"27AAACS1234Q1Z5","period":"2026-04"}`, c)
			var p prepare.Detail
			_ = json.NewDecoder(r.Body).Decode(&p)
			path = base + "/prepared-forms/" + strconv.FormatInt(p.ID, 10) + "/file"
		}
		if rec := do(h, tc.method, path, tc.body, c); rec.Code != tc.want {
			t.Errorf("%s: %d %s, want %d", tc.name, rec.Code, rec.Body, tc.want)
		}
	}
}
