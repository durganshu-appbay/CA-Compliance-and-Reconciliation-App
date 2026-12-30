package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/companies"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/compliance"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/documents"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/forms/prepare"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/liability"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/llmsettings"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/onboarding"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/payroll"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/config"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/database/dbtest"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/portal"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/push"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/recon"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/server"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tally"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tally/tallytest"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tds"
)

const password = "a long test password"

var static = fstest.MapFS{
	"index.html":    {Data: []byte("<html>app shell</html>")},
	"assets/app.js": {Data: []byte("console.log(1)")},
}

func newServer(t *testing.T, cfg config.Config) http.Handler {
	t.Helper()
	h, _ := newServerWithPool(t, cfg)
	return h
}

// newServerWithPool returns a server with one CA user (ca@example.test) whose Tally is a fake
// replaying the invented company's April and May 2026.
func newServerWithPool(t *testing.T, cfg config.Config) (http.Handler, *pgxpool.Pool) {
	t.Helper()
	pool := dbtest.New(t)
	svc := auth.NewService(pool, time.Hour)
	if _, err := svc.CreateUser(context.Background(), "Test Firm", "ca@example.test", "Test CA", auth.RoleCA, password); err != nil {
		t.Fatal(err)
	}
	fake := tallytest.New()
	t.Cleanup(fake.Close)
	store, err := documents.NewLocalStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	docs := documents.NewService(pool, store)
	portalSvc := portal.NewService(pool)
	docs.ReadWith(portalSvc) // portal downloads are read when uploaded
	llmSettings := llmsettings.NewService(pool, cfg.SecretBox, cfg.Mode != config.ModeWeb,
		llmsettings.Fallback{URL: cfg.LLMURL, Model: cfg.LLMModel, Key: cfg.LLMKey})
	return server.New(cfg, server.Services{
		Auth:        svc,
		Companies:   companies.NewService(pool),
		Tally:       tally.NewService(pool, tally.NewClient(fake.URL)),
		Recon:       recon.NewService(pool),
		Onboarding:  onboarding.NewService(pool),
		Documents:   docs,
		Portal:      portalSvc,
		LLMSettings: llmSettings,
		Compliance:  compliance.NewService(pool),
		Push:        push.NewService(pool, tally.NewService(pool, tally.NewClient(fake.URL)), recon.NewService(pool)),
		Payroll:     payroll.NewService(pool).UseDocuments(docs),
		TDS:         tds.NewService(pool, cfg.FVUDir).UseDocuments(docs),
		Liability:   liability.NewService(pool),
		Prepare:     prepare.NewService(pool),
	}, static), pool
}

func do(h http.Handler, method, path, body string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func sessionCookie(t *testing.T, rec *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name == auth.CookieName {
			return c
		}
	}
	t.Fatal("no session cookie set")
	return nil
}

func TestLoginMeLogout(t *testing.T) {
	h := newServer(t, config.Config{SessionTTL: time.Hour})

	rec := do(h, http.MethodPost, "/api/login", `{"email":"ca@example.test","password":"`+password+`"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("login status %d: %s", rec.Code, rec.Body)
	}
	c := sessionCookie(t, rec)
	if !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Secure {
		t.Errorf("cookie flags: HttpOnly=%v SameSite=%v Secure=%v", c.HttpOnly, c.SameSite, c.Secure)
	}

	rec = do(h, http.MethodGet, "/api/me", "", c)
	var me auth.User
	if err := json.NewDecoder(rec.Body).Decode(&me); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("me: status %d err %v", rec.Code, err)
	}
	if me.Email != "ca@example.test" || me.Role != auth.RoleCA {
		t.Errorf("me = %+v", me)
	}

	if rec := do(h, http.MethodPost, "/api/logout", "", c); rec.Code != http.StatusNoContent {
		t.Errorf("logout status %d", rec.Code)
	}
	if rec := do(h, http.MethodGet, "/api/me", "", c); rec.Code != http.StatusUnauthorized {
		t.Errorf("me after logout status %d, want 401", rec.Code)
	}
}

func TestWebModeSetsSecureCookie(t *testing.T) {
	h := newServer(t, config.Config{SessionTTL: time.Hour, SecureCookies: true})
	rec := do(h, http.MethodPost, "/api/login", `{"email":"ca@example.test","password":"`+password+`"}`)
	if !sessionCookie(t, rec).Secure {
		t.Error("cookie is not Secure in web mode")
	}
}

func TestLoginRejects(t *testing.T) {
	h := newServer(t, config.Config{SessionTTL: time.Hour})

	if rec := do(h, http.MethodPost, "/api/login", `{"email":"ca@example.test","password":"wrong password!"}`); rec.Code != http.StatusUnauthorized {
		t.Errorf("wrong password status %d, want 401", rec.Code)
	}
	if rec := do(h, http.MethodPost, "/api/login", `not json`); rec.Code != http.StatusBadRequest {
		t.Errorf("bad body status %d, want 400", rec.Code)
	}

	// A form post from another site cannot send application/json without a CORS preflight.
	req := httptest.NewRequest(http.MethodPost, "/api/login", strings.NewReader(`{"email":"ca@example.test","password":"`+password+`"}`))
	req.Header.Set("Content-Type", "text/plain")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Errorf("text/plain login status %d, want 415", rec.Code)
	}
}

func TestMeWithoutSession(t *testing.T) {
	h := newServer(t, config.Config{SessionTTL: time.Hour})
	if rec := do(h, http.MethodGet, "/api/me", ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("status %d, want 401", rec.Code)
	}
}

func TestStaticAndHealth(t *testing.T) {
	h := newServer(t, config.Config{SessionTTL: time.Hour})
	cases := []struct {
		path, wantBody string
		wantCode       int
	}{
		{"/healthz", "ok", http.StatusOK},
		{"/", "app shell", http.StatusOK},
		{"/assets/app.js", "console.log", http.StatusOK},
		{"/companies/42", "app shell", http.StatusOK}, // client-side route
		{"/api/nope", "", http.StatusNotFound},
	}
	for _, c := range cases {
		rec := do(h, http.MethodGet, c.path, "")
		if rec.Code != c.wantCode || !strings.Contains(rec.Body.String(), c.wantBody) {
			t.Errorf("GET %s: status %d body %q", c.path, rec.Code, rec.Body)
		}
	}
}
