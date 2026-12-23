package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/companies"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/documents"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/config"
)

// upload sends a file the way the screen does: raw bytes, the name in X-File-Name.
func upload(h http.Handler, path, name string, data []byte, c *http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(data))
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("X-File-Name", url.PathEscape(name))
	req.AddCookie(c)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// An invented PDF.
var testPDF = []byte("%PDF-1.4\n% invented test file\ntrailer << >>\n%%EOF\n")

func TestDocumentFilesThroughTheAPI(t *testing.T) {
	h, pool := newServerWithPool(t, config.Config{SessionTTL: time.Hour})
	co, err := companies.NewService(pool).Create(context.Background(), "Test Firm", "Shree Test Traders Pvt Ltd", "AAACS1234Q", "27AAACS1234Q1Z5")
	if err != nil {
		t.Fatal(err)
	}
	c := login(t, h)
	base := "/api/companies/" + strconv.FormatInt(co.ID, 10) + "/document-files"

	rec := upload(h, base+"?code=BANK_STATEMENTS&period=2026-11", "Nov statement ₹.pdf", testPDF, c)
	var f documents.File
	if err := json.NewDecoder(rec.Body).Decode(&f); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("upload: %d %v", rec.Code, err)
	}
	if f.Name != "Nov statement ₹.pdf" || f.Period != "2026-11" || f.UploadedBy != "Test CA" {
		t.Errorf("uploaded %+v", f)
	}

	rec = do(h, http.MethodGet, base, "", c)
	var list []documents.File
	if err := json.NewDecoder(rec.Body).Decode(&list); err != nil || len(list) != 1 {
		t.Fatalf("list: %d %v %+v", rec.Code, err, list)
	}

	// View: the same bytes, shown in place, with headers that stop the browser guessing.
	content := base + "/" + strconv.FormatInt(f.ID, 10) + "/content"
	rec = do(h, http.MethodGet, content, "", c)
	if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), testPDF) {
		t.Fatalf("view: %d, %d bytes", rec.Code, rec.Body.Len())
	}
	hd := rec.Header()
	if hd.Get("Content-Type") != "application/pdf" || hd.Get("X-Content-Type-Options") != "nosniff" ||
		!strings.HasPrefix(hd.Get("Content-Disposition"), "inline") || !strings.Contains(hd.Get("Content-Disposition"), "filename") {
		t.Errorf("view headers: %v", hd)
	}
	rec = do(h, http.MethodGet, content+"?download=1", "", c)
	if !strings.HasPrefix(rec.Header().Get("Content-Disposition"), "attachment") {
		t.Errorf("download: %q", rec.Header().Get("Content-Disposition"))
	}

	// Too large: refused with a message for the screen, before anything is stored.
	rec = upload(h, base+"?code=PAN", "big.pdf", append([]byte("%PDF-"), make([]byte, documents.MaxSize)...), c)
	if rec.Code != http.StatusRequestEntityTooLarge || !strings.Contains(rec.Body.String(), "larger than 25 MB") {
		t.Errorf("too large: %d %s", rec.Code, rec.Body)
	}
	// Wrong content: a field error.
	rec = upload(h, base+"?code=PAN", "pan.pdf", []byte("MZ not a pdf"), c)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"file"`) {
		t.Errorf("wrong type: %d %s", rec.Code, rec.Body)
	}
	// Not sent the way the screen sends it (as a cross-site form would): refused.
	req := httptest.NewRequest(http.MethodPost, base+"?code=PAN", bytes.NewReader(testPDF))
	req.Header.Set("Content-Type", "multipart/form-data; boundary=x")
	req.AddCookie(c)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Errorf("form post: %d", rec.Code)
	}

	// Replace, then remove.
	rec = upload(h, base+"/"+strconv.FormatInt(f.ID, 10)+"/replace", "nov-2.pdf", testPDF, c)
	var g documents.File
	if err := json.NewDecoder(rec.Body).Decode(&g); err != nil || rec.Code != http.StatusOK || g.Period != "2026-11" {
		t.Fatalf("replace: %d %v %+v", rec.Code, err, g)
	}
	if rec = do(h, http.MethodGet, content, "", c); rec.Code != http.StatusNotFound {
		t.Errorf("the replaced file is still served: %d", rec.Code)
	}
	if rec = do(h, http.MethodDelete, base+"/"+strconv.FormatInt(g.ID, 10), "", c); rec.Code != http.StatusNoContent {
		t.Errorf("remove: %d", rec.Code)
	}

	// Another firm sees nothing and changes nothing.
	if _, err := auth.NewService(pool, time.Hour).CreateUser(context.Background(), "Other Firm", "other@example.test", "Other CA", auth.RoleCA, password); err != nil {
		t.Fatal(err)
	}
	rec = do(h, http.MethodPost, "/api/login", `{"email":"other@example.test","password":"`+password+`"}`)
	other := sessionCookie(t, rec)
	h2 := upload(h, base+"?code=PAN", "pan.pdf", testPDF, other)
	if h2.Code != http.StatusNotFound {
		t.Errorf("other firm upload: %d", h2.Code)
	}
	for _, p := range []string{base, base + "/" + strconv.FormatInt(f.ID, 10) + "/content"} {
		if rec := do(h, http.MethodGet, p, "", other); rec.Code != http.StatusNotFound {
			t.Errorf("other firm GET %s: %d", p, rec.Code)
		}
	}
}
