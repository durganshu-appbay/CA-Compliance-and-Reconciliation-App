package server_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/companies"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/connector"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/config"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/database/dbtest"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/server"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tally"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tally/tallytest"
)

// Web mode: the server reaches TallyPrime only through the firm's connector, which signs in with
// its token, takes the requests and returns Tally's answers.
func TestWebModeReachesTallyThroughTheConnector(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.New(t)
	if _, err := auth.NewService(pool, time.Hour).CreateUser(ctx, "Test Firm", "ca@example.test", "Test CA", auth.RoleCA, password); err != nil {
		t.Fatal(err)
	}
	co, err := companies.NewService(pool).Create(ctx, "Test Firm", "Shree Test Traders Pvt Ltd", "AAACS1234Q", "27AAACS1234Q1Z5")
	if err != nil {
		t.Fatal(err)
	}
	tokens := connector.NewTokens(pool)
	token, err := tokens.Create(ctx, "Test Firm", "Office PC")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tokens.Create(ctx, "No Such Firm", "PC"); err == nil {
		t.Error("a token for a firm that does not exist")
	}
	relay := connector.NewRelay(300 * time.Millisecond)
	client := tally.NewClientWithHTTP("http://tally-connector", &http.Client{Transport: relay, Timeout: time.Minute})
	h := server.New(config.Config{Mode: config.ModeWeb, SessionTTL: time.Hour}, server.Services{
		Auth: auth.NewService(pool, time.Hour), Companies: companies.NewService(pool),
		Tally: tally.NewService(pool, client), Relay: relay, Connectors: tokens,
	}, static)
	app := httptest.NewServer(h)
	defer app.Close()
	c := login(t, h)
	companiesURL := "/api/companies/" + strconv.FormatInt(co.ID, 10) + "/tally/companies"

	// No connector running: the CA is told so.
	rec := do(h, http.MethodGet, companiesURL, "", c)
	if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), "connector is not connected") {
		t.Errorf("without a connector: %d %s", rec.Code, rec.Body)
	}
	// A wrong token is refused.
	bad := connector.Agent{App: app.URL, Token: "not-the-token", TallyURL: "http://127.0.0.1:1"}
	if err := bad.Once(ctx); err == nil || !strings.Contains(err.Error(), "refused the token") {
		t.Errorf("wrong token: %v", err)
	}

	fake := tallytest.New()
	defer fake.Close()
	agent := connector.Agent{App: app.URL, Token: token, TallyURL: fake.URL}
	runCtx, stop := context.WithCancel(ctx)
	defer stop()
	go func() { _ = agent.Run(runCtx) }()

	rec = do(h, http.MethodGet, companiesURL, "", c)
	var open []struct{ Name string }
	if err := json.NewDecoder(rec.Body).Decode(&open); err != nil || rec.Code != http.StatusOK || len(open) != 1 || open[0].Name != "Test Softworks Pvt Ltd" {
		t.Fatalf("through the connector: %d %v %+v", rec.Code, err, open)
	}
}
