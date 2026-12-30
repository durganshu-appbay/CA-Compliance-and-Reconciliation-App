package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/companies"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/config"
)

func inventedESICTemplate(t *testing.T, headers ...string) []byte {
	t.Helper()
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()
	for i, h := range headers {
		cell, _ := excelize.CoordinatesToCellName(i+1, 1)
		_ = f.SetCellStr("Sheet1", cell, h)
	}
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// The ESIC template: matched once by a person, then a copy is filled; a template with other
// headers is matched again. What the portals said is recorded per file, per firm.
func TestESICTemplateAndPortalResults(t *testing.T) {
	h, pool := newServerWithPool(t, config.Config{SessionTTL: time.Hour})
	ctx := context.Background()
	co, err := companies.NewService(pool).Create(ctx, "Test Firm", "Shree Test Traders Pvt Ltd", "AAACS1234Q", "27AAACS1234Q1Z5")
	if err != nil {
		t.Fatal(err)
	}
	ca := login(t, h)
	base := "/api/companies/" + strconv.FormatInt(co.ID, 10)
	if rec := upload(h, base+"/document-files?code=SALARY_REGISTER&period=2026-04", "salary.csv", readFile(t, "../payroll/testdata/salary-register-202604.csv"), ca); rec.Code != http.StatusOK {
		t.Fatalf("salary register: %d %s", rec.Code, rec.Body)
	}
	// Without a template, the app's own layout.
	if rec := do(h, http.MethodGet, base+"/payroll/esic?period=2026-04", "", ca); rec.Code != http.StatusOK {
		t.Fatalf("built-in ESIC file: %d %s", rec.Code, rec.Body)
	}
	if rec := upload(h, base+"/payroll/esic-template", "esic.xlsx", inventedESICTemplate(t, "Name", "Age"), ca); rec.Code != http.StatusBadRequest {
		t.Errorf("not an ESIC template: %d %s", rec.Code, rec.Body)
	}
	headers := []string{"IP Number", "IP Name", "No of Days for which wages paid", "Total Monthly Wages", "Remarks"}
	rec := upload(h, base+"/payroll/esic-template", "esic.xlsx", inventedESICTemplate(t, headers...), ca)
	var v struct {
		Fingerprint string
		Suggested   []string
		Confirmed   []string
	}
	if err := json.NewDecoder(rec.Body).Decode(&v); err != nil || rec.Code != http.StatusOK || v.Confirmed != nil || len(v.Suggested) != 5 {
		t.Fatalf("template: %d %+v %v", rec.Code, v, err)
	}
	if rec := do(h, http.MethodGet, base+"/payroll/esic?period=2026-04", "", ca); rec.Code != http.StatusConflict {
		t.Errorf("before the matching is confirmed: %d", rec.Code)
	}
	match := `{"fingerprint":"` + v.Fingerprint + `","fields":["ip","name","days","wages",""]}`
	if rec := do(h, http.MethodPut, base+"/payroll/esic-template/match", strings.Replace(match, `"name",`, `"",`, 1), ca); rec.Code != http.StatusBadRequest {
		t.Errorf("no name column: %d", rec.Code)
	}
	if rec := do(h, http.MethodPut, base+"/payroll/esic-template/match", match, ca); rec.Code != http.StatusOK {
		t.Fatalf("match: %d %s", rec.Code, rec.Body)
	}
	rec = do(h, http.MethodGet, base+"/payroll/esic?period=2026-04", "", ca)
	f, err := excelize.OpenReader(bytes.NewReader(rec.Body.Bytes()))
	if err != nil || rec.Code != http.StatusOK {
		t.Fatalf("filled: %d %v", rec.Code, err)
	}
	if v, _ := f.GetCellValue("Sheet1", "B2"); v == "" {
		t.Error("the filled copy has no name in B2")
	}
	_ = f.Close()
	// A new template with other headers must be matched again.
	if rec := upload(h, base+"/payroll/esic-template", "esic2.xlsx", inventedESICTemplate(t, append(headers, "Mobile")...), ca); rec.Code != http.StatusOK {
		t.Fatalf("new template: %d", rec.Code)
	}
	if rec := do(h, http.MethodGet, base+"/payroll/esic?period=2026-04", "", ca); rec.Code != http.StatusConflict {
		t.Errorf("a changed template was used without a new matching: %d", rec.Code)
	}

	// What the portal said.
	if rec := do(h, http.MethodPost, base+"/submission-results", `{"kind":"ecr","period":"2026-04","result":"rejected"}`, ca); rec.Code != http.StatusBadRequest {
		t.Errorf("a rejection without a note: %d", rec.Code)
	}
	if rec := do(h, http.MethodPost, base+"/submission-results", `{"kind":"tds","period":"2026-27 Q1","result":"accepted"}`, ca); rec.Code != http.StatusOK {
		t.Errorf("accepted: %d %s", rec.Code, rec.Body)
	}
	if rec := do(h, http.MethodPost, base+"/submission-results", `{"kind":"ecr","period":"2026-04","result":"rejected","note":"Invented: UAN not linked"}`, ca); rec.Code != http.StatusOK {
		t.Errorf("rejected: %d %s", rec.Code, rec.Body)
	}
	rec = do(h, http.MethodGet, base+"/submission-results", "", ca)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "UAN not linked") || !strings.Contains(rec.Body.String(), "2026-27 Q1") {
		t.Errorf("results: %d %s", rec.Code, rec.Body)
	}
	if _, err := auth.NewService(pool, time.Hour).CreateUser(ctx, "Other Firm", "ca@other.test", "Other CA", auth.RoleCA, password); err != nil {
		t.Fatal(err)
	}
	other := sessionCookie(t, do(h, http.MethodPost, "/api/login", `{"email":"ca@other.test","password":"`+password+`"}`))
	for _, path := range []string{"/submission-results", "/payroll/esic-template"} {
		if rec := do(h, http.MethodGet, base+path, "", other); rec.Code != http.StatusNotFound {
			t.Errorf("another firm reads %s: %d", path, rec.Code)
		}
	}
	if rec := do(h, http.MethodPost, base+"/submission-results", `{"kind":"ecr","period":"2026-04","result":"accepted"}`, other); rec.Code != http.StatusNotFound {
		t.Errorf("another firm records: %d", rec.Code)
	}
	var audited int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE entity IN ('portal_submission_result', 'esic_template_match')`).Scan(&audited); err != nil || audited != 3 {
		t.Errorf("%d audit entries, want 3 (%v)", audited, err)
	}
}
