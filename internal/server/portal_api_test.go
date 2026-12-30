package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/companies"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/config"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/portal"
)

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// The portal downloads are invented test files; see internal/portal/*/testdata.
func TestPortalDataThroughTheAPI(t *testing.T) {
	h, pool := newServerWithPool(t, config.Config{SessionTTL: time.Hour})
	co, err := companies.NewService(pool).Create(context.Background(), "Test Firm", "Shree Test Traders Pvt Ltd",
		"AAACS1234Q", "27AAACS1234Q1Z5")
	if err != nil {
		t.Fatal(err)
	}
	c := login(t, h)
	base := "/api/companies/" + strconv.FormatInt(co.ID, 10)

	uploads := []struct{ code, period, name, path string }{
		{"GSTR2B", "2026-04", "gstr2b.json", "../portal/gstr2b/testdata/gstr2b-202604.json"},
		{"GST_FILED", "2026-04", "gstr3b.pdf", "../portal/gstr3b/testdata/gstr3b-202604.pdf"},
		{"FORM168_AIS", "2025-26", "26as.txt", "../portal/form26as/testdata/form26as-2025-26.txt"},
		{"FORM168_AIS", "2025-26", "ais.json", "../portal/gstr2b/testdata/gstr2b-202604.json"}, // stored, not read
	}
	for _, u := range uploads {
		rec := upload(h, base+"/document-files?code="+u.code+"&period="+u.period, u.name, readFile(t, u.path), c)
		if rec.Code != http.StatusOK {
			t.Fatalf("upload %s: %d %s", u.name, rec.Code, rec.Body)
		}
	}

	rec := do(h, http.MethodGet, base+"/portal", "", c)
	var reads []portal.Read
	if err := json.NewDecoder(rec.Body).Decode(&reads); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("portal: %d %v", rec.Code, err)
	}
	kinds := map[string]portal.Read{}
	for _, r := range reads {
		kinds[r.Kind] = r
	}
	if len(reads) != 4 || kinds["gstr2b"].GSTIN != "27AAACS1234Q1Z5" || kinds["form26as"].PAN != "AAACS1234Q" ||
		kinds["gstr3b"].Period != "2026-04" || kinds["not_read"].FileName != "ais.json" || kinds["gstr2b"].ReadBy != "Test CA" {
		t.Errorf("reads = %+v", reads)
	}
	var sum3b struct{ Blanks int }
	if err := json.Unmarshal(kinds["gstr3b"].Summary, &sum3b); err != nil || sum3b.Blanks != 0 {
		t.Errorf("GSTR-3B summary = %s", kinds["gstr3b"].Summary)
	}

	// Removing a file takes what was read from it off the list.
	del := do(h, http.MethodDelete, base+"/document-files/"+strconv.FormatInt(kinds["not_read"].DocumentID, 10), "", c)
	if del.Code != http.StatusNoContent {
		t.Fatalf("remove: %d", del.Code)
	}
	rec = do(h, http.MethodGet, base+"/portal", "", c)
	reads = nil
	if err := json.NewDecoder(rec.Body).Decode(&reads); err != nil || len(reads) != 3 {
		t.Errorf("after remove: %d reads, %v", len(reads), err)
	}
}

func TestPortalUploadsAreRefusedWithAReason(t *testing.T) {
	h, pool := newServerWithPool(t, config.Config{SessionTTL: time.Hour})
	co, err := companies.NewService(pool).Create(context.Background(), "Test Firm", "Shree Test Traders Pvt Ltd",
		"AAACS1234Q", "27AAACS1234Q1Z5")
	if err != nil {
		t.Fatal(err)
	}
	c := login(t, h)
	base := "/api/companies/" + strconv.FormatInt(co.ID, 10)
	twoB := string(readFile(t, "../portal/gstr2b/testdata/gstr2b-202604.json"))

	cases := []struct{ name, code, period, file, body, want string }{
		{"another month", "GSTR2B", "2026-05", "2b.json", twoB, "This GSTR-2B is for April 2026, not May 2026."},
		{"another GSTIN", "GSTR2B", "2026-04", "2b.json", strings.Replace(twoB, `"gstin": "27AAACS1234Q1Z5"`, `"gstin": "29AABCK1234L1Z2"`, 1),
			"This file is for GSTIN 29AABCK1234L1Z2, which is not one of this company's GSTINs."},
		{"not a GSTR-2B", "GSTR2B", "2026-04", "2b.json", `{"hello":"world"}`, "This is not a GSTR-2B JSON file from the GST portal"},
		{"GSTR-2B as GSTR-1", "GST_FILED", "2026-04", "1.json", twoB, "This is not a GSTR-1 JSON file"},
		{"26AS of another year", "FORM168_AIS", "2026-27", "26as.txt", string(readFile(t, "../portal/form26as/testdata/form26as-2025-26.txt")),
			"This Form 26AS is for 2025-26, not 2026-27."},
		{"26AS of another PAN", "FORM168_AIS", "2025-26", "26as.txt",
			strings.Replace(string(readFile(t, "../portal/form26as/testdata/form26as-2025-26.txt")), "^AAACS1234Q^", "^AABCK1234L^", 1),
			"This Form 26AS is for PAN AABCK1234L, not this company's PAN."},
	}
	for _, tc := range cases {
		rec := upload(h, base+"/document-files?code="+tc.code+"&period="+tc.period, tc.file, []byte(tc.body), c)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), tc.want) {
			t.Errorf("%s: %d %s, want 400 with %q", tc.name, rec.Code, rec.Body, tc.want)
		}
	}
	// Nothing was stored for a refused file.
	var files, reads int
	if err := pool.QueryRow(context.Background(), `SELECT (SELECT count(*) FROM company_documents), (SELECT count(*) FROM portal_reads)`).Scan(&files, &reads); err != nil || files != 0 || reads != 0 {
		t.Errorf("%d files and %d reads stored, want none (%v)", files, reads, err)
	}
	if rec := do(h, http.MethodGet, "/api/companies/999999/portal", "", c); rec.Code != http.StatusNotFound {
		t.Errorf("unknown company: %d", rec.Code)
	}
}

// The figures of a filed GSTR-3B are checked through the API (all ~90 of them in one body); a PDF
// whose layout is not recognised is kept for typing in, not refused.
func TestGSTR3BCheckThroughTheAPI(t *testing.T) {
	h, pool := newServerWithPool(t, config.Config{SessionTTL: time.Hour})
	co, err := companies.NewService(pool).Create(context.Background(), "Test Firm", "Shree Test Traders Pvt Ltd", "AAACS1234Q", "27AAACS1234Q1Z5")
	if err != nil {
		t.Fatal(err)
	}
	c := login(t, h)
	base := "/api/companies/" + strconv.FormatInt(co.ID, 10)
	for _, file := range []string{"gstr3b-202604.pdf", "not-gstr3b.pdf"} {
		if rec := upload(h, base+"/document-files?code=GST_FILED&period=2026-04", file, readFile(t, "../portal/gstr3b/testdata/"+file), c); rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", file, rec.Code, rec.Body)
		}
	}
	var reads []struct {
		ID      int64
		Kind    string
		GSTIN   string
		Summary struct {
			Cells         []json.RawMessage
			NotRecognised string
		}
	}
	if err := json.NewDecoder(do(h, http.MethodGet, base+"/portal", "", c).Body).Decode(&reads); err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, r := range reads {
		if r.Kind != "gstr3b" {
			continue
		}
		cells, _ := json.Marshal(r.Summary.Cells)
		body := `{"gstin":"27AAACS1234Q1Z5","cells":` + string(cells) + `}`
		rec := do(h, http.MethodPost, base+"/portal/"+strconv.FormatInt(r.ID, 10)+"/gstr3b-check", body, c)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"gstin":"27AAACS1234Q1Z5"`) {
			t.Errorf("check of %q (not recognised: %q): %d %s", r.GSTIN, r.Summary.NotRecognised, rec.Code, rec.Body)
		}
		checked++
	}
	if checked != 2 {
		t.Errorf("%d GSTR-3B reads, want 2 (one not recognised)", checked)
	}
}
