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
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/config"
)

// Only the CA approves and pushes entries to Tally, and the server enforces it.
func TestOnlyTheCAApprovesAndPushesThroughTheAPI(t *testing.T) {
	h, pool := newServerWithPool(t, config.Config{SessionTTL: time.Hour})
	ctx := context.Background()
	co, err := companies.NewService(pool).Create(ctx, "Test Firm", "Shree Test Traders Pvt Ltd", "AAACS1234Q", "27AAACS1234Q1Z5")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := auth.NewService(pool, time.Hour).CreateUser(ctx, "Test Firm", "trainee@example.test", "Test Trainee",
		auth.RoleTrainee, password); err != nil {
		t.Fatal(err)
	}
	ca := login(t, h)
	rec := do(h, http.MethodPost, "/api/login", `{"email":"trainee@example.test","password":"`+password+`"}`)
	trainee := sessionCookie(t, rec)
	base := "/api/companies/" + strconv.FormatInt(co.ID, 10)
	syncBooks(t, h, ca, base)

	body := `{"type":"Journal","date":"2026-04-02","narration":"Invented adjustment",
		"lines":[{"ledger":"Office Rent","paise":-10000},{"ledger":"Test Bank Current A/c","paise":10000}]}`
	rec = do(h, http.MethodPost, base+"/push", body, trainee)
	var created struct{ ID int64 }
	if err := json.NewDecoder(rec.Body).Decode(&created); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("propose: %d %v", rec.Code, err)
	}
	entry := base + "/push/" + strconv.FormatInt(created.ID, 10)
	if rec := do(h, http.MethodPost, entry+"/approve", "", trainee); rec.Code != http.StatusForbidden {
		t.Errorf("trainee approve: %d", rec.Code)
	}
	if rec := do(h, http.MethodPost, entry+"/approve", "", ca); rec.Code != http.StatusNoContent {
		t.Fatalf("CA approve: %d %s", rec.Code, rec.Body)
	}
	if rec := do(h, http.MethodPost, entry+"/send", "", trainee); rec.Code != http.StatusForbidden {
		t.Errorf("trainee push: %d", rec.Code)
	}
	rec = do(h, http.MethodGet, entry+"/preview", "", trainee)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Office Rent") {
		t.Errorf("preview: %d %s", rec.Code, rec.Body)
	}
	// Unbalanced entries are refused.
	bad := strings.Replace(body, `"paise":10000`, `"paise":9000`, 1)
	if rec := do(h, http.MethodPost, base+"/push", bad, trainee); rec.Code != http.StatusBadRequest {
		t.Errorf("unbalanced: %d %s", rec.Code, rec.Body)
	}
}
