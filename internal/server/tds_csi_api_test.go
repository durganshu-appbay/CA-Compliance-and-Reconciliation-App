package server_test

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/companies"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/config"
)

// The quarter's challan file (.csi) is uploaded on the TDS tab: it must be the company's TAN's,
// is stored and audited like every upload, and another firm cannot reach it.
func TestChallanFileUpload(t *testing.T) {
	h, pool := newServerWithPool(t, config.Config{SessionTTL: time.Hour})
	ctx := context.Background()
	co, err := companies.NewService(pool).Create(ctx, "Test Firm", "Shree Test Traders Pvt Ltd", "AAACS1234Q", "27AAACS1234Q1Z5")
	if err != nil {
		t.Fatal(err)
	}
	ca := login(t, h)
	base := "/api/companies/" + strconv.FormatInt(co.ID, 10)
	csi := []byte("1^invented challan line^\r\n")
	path := base + "/tds/csi?fy=2026-27&quarter=Q1"
	if rec := upload(h, path, "MUMS12345A301226.csi", csi, ca); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "TAN in its details") {
		t.Errorf("no company TAN: %d %s", rec.Code, rec.Body)
	}
	if _, err := pool.Exec(ctx, `UPDATE companies SET tan = 'MUMS12345A' WHERE id = $1`, co.ID); err != nil {
		t.Fatal(err)
	}
	if rec := upload(h, path, "MUMT99999B301226.csi", csi, ca); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "for TAN MUMT99999B") {
		t.Errorf("another TAN: %d %s", rec.Code, rec.Body)
	}
	if rec := upload(h, base+"/tds/csi?fy=2026-27&quarter=Q9", "MUMS12345A301226.csi", csi, ca); rec.Code != http.StatusBadRequest {
		t.Errorf("a bad quarter: %d", rec.Code)
	}
	if rec := upload(h, path, "MUMS12345A301226.csi", csi, ca); rec.Code != http.StatusOK {
		t.Fatalf("upload: %d %s", rec.Code, rec.Body)
	}
	var stored, audited int
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM company_documents WHERE document_code = 'TDS_CSI' AND period = '2026-04'),
		(SELECT count(*) FROM audit_log WHERE entity = 'company_document')`).Scan(&stored, &audited); err != nil || stored != 1 || audited != 1 {
		t.Errorf("stored %d, audited %d (%v)", stored, audited, err)
	}
	if _, err := auth.NewService(pool, time.Hour).CreateUser(ctx, "Other Firm", "ca@other.test", "Other CA", auth.RoleCA, password); err != nil {
		t.Fatal(err)
	}
	other := sessionCookie(t, do(h, http.MethodPost, "/api/login", `{"email":"ca@other.test","password":"`+password+`"}`))
	if rec := upload(h, path, "MUMS12345A301226.csi", csi, other); rec.Code != http.StatusNotFound {
		t.Errorf("another firm: %d", rec.Code)
	}
}
