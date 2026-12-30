package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/config"
)

// Compliance values through the API: every role sees them; a trainee cannot propose; a manager
// can, but only a CA confirms; another firm's CA cannot confirm the firm's own value.
func TestComplianceValuesThroughTheAPI(t *testing.T) {
	h, pool := newServerWithPool(t, config.Config{SessionTTL: time.Hour})
	ctx := context.Background()
	as := auth.NewService(pool, time.Hour)
	for _, u := range []struct {
		firm, email string
		role        auth.Role
	}{{"Test Firm", "trainee@example.test", auth.RoleTrainee}, {"Test Firm", "manager@example.test", auth.RoleManager},
		{"Other Firm", "ca@other.test", auth.RoleCA}} {
		if _, err := as.CreateUser(ctx, u.firm, u.email, "Test User", u.role, password); err != nil {
			t.Fatal(err)
		}
	}
	signIn := func(email string) *http.Cookie {
		return sessionCookie(t, do(h, http.MethodPost, "/api/login", `{"email":"`+email+`","password":"`+password+`"}`))
	}
	ca, trainee, manager, other := login(t, h), signIn("trainee@example.test"), signIn("manager@example.test"), signIn("ca@other.test")

	rec := do(h, http.MethodGet, "/api/compliance-values", "", trainee)
	var items []struct {
		ID      string
		Current struct{ Status string }
	}
	if err := json.NewDecoder(rec.Body).Decode(&items); err != nil || rec.Code != http.StatusOK || len(items) < 100 {
		t.Fatalf("list: %d %v, %d items", rec.Code, err, len(items))
	}

	body := `{"item":"rate.gst_interest_late_payment","amount":2400,"from":"2027-04-01","source":"Test notification 1/2027"}`
	if rec := do(h, http.MethodPost, "/api/compliance-values/impact", body, trainee); rec.Code != http.StatusOK {
		t.Errorf("impact: %d %s", rec.Code, rec.Body)
	}
	if rec := do(h, http.MethodPost, "/api/compliance-values", body, trainee); rec.Code != http.StatusForbidden {
		t.Errorf("trainee proposes: %d", rec.Code)
	}
	if rec := do(h, http.MethodPost, "/api/compliance-values", `{"item":"rate.gst_interest_late_payment","amount":2400}`, manager); rec.Code != http.StatusBadRequest {
		t.Errorf("no source: %d %s", rec.Code, rec.Body)
	}
	rec = do(h, http.MethodPost, "/api/compliance-values", body, manager)
	var created struct{ ID int64 }
	if err := json.NewDecoder(rec.Body).Decode(&created); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("manager proposes: %d %v", rec.Code, err)
	}
	confirm := "/api/compliance-values/" + strconv.FormatInt(created.ID, 10) + "/confirm"
	if rec := do(h, http.MethodPost, confirm, "", manager); rec.Code != http.StatusForbidden {
		t.Errorf("manager confirms: %d", rec.Code)
	}
	if rec := do(h, http.MethodPost, confirm, "", other); rec.Code != http.StatusNotFound {
		t.Errorf("another firm's CA confirms: %d", rec.Code)
	}
	if rec := do(h, http.MethodPost, confirm, "", ca); rec.Code != http.StatusNoContent {
		t.Errorf("CA confirms: %d %s", rec.Code, rec.Body)
	}
}
