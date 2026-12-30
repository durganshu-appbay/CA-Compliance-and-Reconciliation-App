// Command e2eserver starts the app for the Playwright tests in web/e2e. Development only.
//
// It creates a fresh database (dropping any left over from earlier runs), migrates it, adds
// the invented test firm, user and company, starts a fake TallyPrime that replays
// internal/tally/testdata, and serves the app on CA_E2E_ADDR (default 127.0.0.1:8091, this PC only) as the
// restricted ca_runtime role, like the real server.
//
// It needs CA_TEST_DATABASE_URL, the same owner role the Go tests use. Build web/ first:
// the app is embedded at compile time.
package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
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
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/database"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/llm/llmtest"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/secret"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/portal"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/push"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/recon"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/server"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tally"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tally/tallytest"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tds"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/web"
)

// Test login, also used by web/e2e. Invented; only ever exists in a throwaway database.
const (
	email    = "ca@e2e.test"
	password = "e2e test password"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "e2eserver:", err)
		os.Exit(1)
	}
}

func run() error {
	ctx := context.Background()
	adminURL := os.Getenv("CA_TEST_DATABASE_URL")
	if adminURL == "" {
		return fmt.Errorf("CA_TEST_DATABASE_URL is not set")
	}
	addr := os.Getenv("CA_E2E_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8091"
	}

	admin, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		return err
	}
	defer func() { _ = admin.Close(ctx) }()
	if err := dropOld(ctx, admin); err != nil {
		return err
	}
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	name := "ca_e2e_" + hex.EncodeToString(b)
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		return err
	}
	defer func() { _, _ = admin.Exec(context.Background(), "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)") }()

	u, err := url.Parse(adminURL)
	if err != nil {
		return err
	}
	u.Path = "/" + name
	if err := database.MigrateUp(ctx, u.String()); err != nil {
		return err
	}
	pcfg, err := pgxpool.ParseConfig(u.String())
	if err != nil {
		return err
	}
	pcfg.AfterConnect = func(ctx context.Context, c *pgx.Conn) error {
		_, err := c.Exec(ctx, "SET ROLE ca_runtime")
		return err
	}
	pool, err := pgxpool.NewWithConfig(ctx, pcfg)
	if err != nil {
		return err
	}
	defer pool.Close()

	authSvc := auth.NewService(pool, time.Hour)
	if _, err := authSvc.CreateUser(ctx, "E2E Test Firm", email, "E2E Test CA", auth.RoleCA, password); err != nil {
		return err
	}
	// The firm's admin, for Settings, AI model.
	if _, err := authSvc.CreateUser(ctx, "E2E Test Firm", "admin@e2e.test", "E2E Test Admin", auth.RoleAdmin, password); err != nil {
		return err
	}
	if _, err := companies.NewService(pool).Create(ctx, "E2E Test Firm", "Shree Test Traders Pvt Ltd",
		"AAACS1234Q", "27AAACS1234Q1Z5"); err != nil {
		return err
	}

	fake := tallytest.New()
	defer fake.Close()
	// Uploaded files go to a throwaway folder, removed with the database when the server stops.
	docsDir, err := os.MkdirTemp("", "ca-e2e-documents-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(docsDir) }()
	store, err := documents.NewLocalStore(docsDir)
	if err != nil {
		return err
	}
	// A fake language model suggests TDS for a TDS ledger; the suggestion job runs on River.
	model := llmtest.New(func(text string) string {
		if strings.Contains(text, "TDS") {
			return "tds"
		}
		return "unknown"
	})
	defer model.Close()
	tallySvc := tally.NewService(pool, tally.NewClient(fake.URL))
	// The AI model settings: a throwaway master key; with nothing saved, the fake model is used.
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return err
	}
	box, err := secret.ParseKey(base64.StdEncoding.EncodeToString(key))
	if err != nil {
		return err
	}
	llmSettings := llmsettings.NewService(pool, box, true, llmsettings.Fallback{URL: model.URL, Model: "e2e-fake-model"})
	jobs, err := tally.NewScheduler(pool, tallySvc, 0, llmSettings.ClientFor)
	if err != nil {
		return err
	}
	if err := jobs.Start(ctx); err != nil {
		return err
	}
	defer func() { _ = jobs.Stop(context.Background()) }()
	cfg := config.Config{SessionTTL: time.Hour}
	docs := documents.NewService(pool, store)
	portalSvc := portal.NewService(pool)
	docs.ReadWith(portalSvc) // portal downloads are read when uploaded
	srv := &http.Server{Addr: addr, ReadHeaderTimeout: 10 * time.Second, Handler: server.New(cfg, server.Services{
		Auth:        authSvc,
		Companies:   companies.NewService(pool),
		Tally:       tallySvc,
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
	}, web.Dist())}

	go func() {
		stop := make(chan os.Signal, 1)
		signal.Notify(stop, os.Interrupt)
		<-stop
		_ = srv.Shutdown(context.Background())
	}()
	slog.Info("e2e server listening", "addr", addr, "database", name)
	if err := srv.ListenAndServe(); err != http.ErrServerClosed {
		return err
	}
	return nil
}

// dropOld removes databases left by earlier runs that did not shut down cleanly.
func dropOld(ctx context.Context, admin *pgx.Conn) error {
	rows, err := admin.Query(ctx, `SELECT datname FROM pg_database WHERE datname LIKE 'ca\_e2e\_%'`)
	if err != nil {
		return err
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, n := range names {
		if _, err := admin.Exec(ctx, "DROP DATABASE IF EXISTS "+pgx.Identifier{n}.Sanitize()+" WITH (FORCE)"); err != nil {
			return err
		}
	}
	return nil
}
