// Command server runs the CA Compliance server, as a console program, a Windows service or a Linux container.
//
// Usage:
//
//	server [run]                                   start the server (migrates the database first)
//	server migrate up|down                         apply all migrations, or roll back the last one
//	server create-user -firm F -email E -name N -role R   add a user; reads the password from stdin
//	server create-company -firm F -name N -pan P -gstin G  add a client company with one GSTIN
//	server service install|uninstall|start|stop    manage the Windows service
//
// Settings come from environment variables; see internal/platform/config.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/kardianos/service"
	"github.com/riverqueue/river"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/companies"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/compliance"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/connector"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/documents"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/forms/prepare"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/liability"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/llmsettings"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/onboarding"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/payroll"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/config"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/database"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/portal"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/push"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/recon"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/server"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tally"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tds"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/web"
)

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, nil)))
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	cmd := "run"
	if len(args) > 0 {
		cmd, args = args[0], args[1:]
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx := context.Background()

	switch cmd {
	case "run":
		svc, err := newService(cfg)
		if err != nil {
			return err
		}
		return svc.Run()
	case "migrate":
		if len(args) != 1 {
			return errors.New("usage: server migrate up|down")
		}
		switch args[0] {
		case "up":
			return database.MigrateUp(ctx, cfg.MigrateDatabaseURL)
		case "down":
			return database.MigrateDown(ctx, cfg.MigrateDatabaseURL)
		}
		return errors.New("usage: server migrate up|down")
	case "create-user":
		return createUser(ctx, cfg, args)
	case "create-company":
		return createCompany(ctx, cfg, args)
	case "create-connector-token":
		return createConnectorToken(ctx, cfg, args)
	case "service":
		if len(args) != 1 {
			return errors.New("usage: server service install|uninstall|start|stop")
		}
		svc, err := newService(cfg)
		if err != nil {
			return err
		}
		return service.Control(svc, args[0])
	}
	return fmt.Errorf("unknown command %q", cmd)
}

func createUser(ctx context.Context, cfg config.Config, args []string) error {
	fs := flag.NewFlagSet("create-user", flag.ContinueOnError)
	firm := fs.String("firm", "", "CA firm name (created if it does not exist)")
	email := fs.String("email", "", "login email")
	name := fs.String("name", "", "full name")
	role := fs.String("role", "", "ca, manager, trainee or admin")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *firm == "" || *email == "" || *name == "" || *role == "" {
		return errors.New("-firm, -email, -name and -role are required")
	}

	fmt.Fprint(os.Stderr, "Password: ")
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && line == "" {
		return fmt.Errorf("read password: %w", err)
	}
	password := strings.TrimRight(line, "\r\n")

	pool, err := database.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	u, err := auth.NewService(pool, cfg.SessionTTL).CreateUser(ctx, *firm, *email, *name, auth.Role(*role), password)
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "Created user %d (%s)\n", u.ID, u.Role)
	return nil
}

func createCompany(ctx context.Context, cfg config.Config, args []string) error {
	fs := flag.NewFlagSet("create-company", flag.ContinueOnError)
	firm := fs.String("firm", "", "CA firm name (must exist)")
	name := fs.String("name", "", "company's legal name")
	pan := fs.String("pan", "", "company PAN")
	gstin := fs.String("gstin", "", "company GSTIN")
	if err := fs.Parse(args); err != nil {
		return err
	}
	pool, err := database.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	c, err := companies.NewService(pool).Create(ctx, *firm, *name, *pan, *gstin)
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "Created company %d\n", c.ID)
	return nil
}

// createConnectorToken makes the token a firm's Tally connector signs in with (web mode).
func createConnectorToken(ctx context.Context, cfg config.Config, args []string) error {
	fs := flag.NewFlagSet("create-connector-token", flag.ContinueOnError)
	firm := fs.String("firm", "", "CA firm name (must exist)")
	name := fs.String("name", "", "where the connector runs, such as Office PC")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *firm == "" || *name == "" {
		return errors.New("-firm and -name are required")
	}
	pool, err := database.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	token, err := connector.NewTokens(pool).Create(ctx, *firm, *name)
	if err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "Give this token to the Tally connector (CA_CONNECTOR_TOKEN). It is shown only once:")
	fmt.Println(token)
	return nil
}

// program runs the HTTP server under kardianos/service, which handles both console and Windows service runs.
type program struct {
	cfg   config.Config
	http  *http.Server
	river *river.Client[pgx.Tx] // nil unless CA_TALLY_SYNC_EVERY is set
}

func newService(cfg config.Config) (service.Service, error) {
	// The installed service gets the same CA_* settings as the shell that installed it.
	env := map[string]string{}
	for _, kv := range os.Environ() {
		if k, v, ok := strings.Cut(kv, "="); ok && strings.HasPrefix(k, "CA_") {
			env[k] = v
		}
	}
	return service.New(&program{cfg: cfg}, &service.Config{
		Name:        "CACompliance",
		DisplayName: "CA Compliance server",
		Description: "Serves the CA Compliance and Reconciliation app.",
		Arguments:   []string{"run"},
		EnvVars:     env,
	})
}

func (p *program) Start(service.Service) error {
	ctx := context.Background()
	if err := database.MigrateUp(ctx, p.cfg.MigrateDatabaseURL); err != nil {
		return err
	}
	// Without its documents folder the server does not start, so files never land elsewhere.
	store, err := documents.NewLocalStore(p.cfg.DocumentsDir)
	if err != nil {
		return err
	}
	pool, err := database.Open(ctx, p.cfg.DatabaseURL)
	if err != nil {
		return err
	}
	// Offline, the server reaches TallyPrime on the office network. In web mode it cannot: each
	// firm's Tally connector takes the requests from the relay.
	tallyClient := tally.NewClient(p.cfg.TallyURL)
	var relay *connector.Relay
	var connectors *connector.Tokens
	if p.cfg.Mode == config.ModeWeb {
		relay, connectors = connector.NewRelay(30*time.Second), connector.NewTokens(pool)
		tallyClient = tally.NewClientWithHTTP("http://tally-connector", &http.Client{Transport: relay, Timeout: 5 * time.Minute})
	}
	tallySvc := tally.NewService(pool, tallyClient)
	// Each firm's AI model: its saved settings (Settings, AI model), else the CA_LLM_* variables.
	llmSettings := llmsettings.NewService(pool, p.cfg.SecretBox, p.cfg.Mode == config.ModeOffline,
		llmsettings.Fallback{URL: p.cfg.LLMURL, Model: p.cfg.LLMModel, Key: p.cfg.LLMKey})
	// River runs the scheduled sync and the language model's jobs (a firm may turn its model on
	// at any time, so it always runs).
	if p.river, err = tally.NewScheduler(pool, tallySvc, p.cfg.TallySyncEvery, llmSettings.ClientFor); err != nil {
		return err
	}
	if err := p.river.Start(ctx); err != nil {
		return err
	}
	slog.Info("background jobs on", "tallySyncEvery", p.cfg.TallySyncEvery, "serverLLM", p.cfg.LLMURL != "", "secretKey", p.cfg.SecretBox != nil)
	docs := documents.NewService(pool, store)
	portalSvc := portal.NewService(pool)
	docs.ReadWith(portalSvc) // portal downloads are read when uploaded
	svc := server.Services{
		Auth:        auth.NewService(pool, p.cfg.SessionTTL),
		Companies:   companies.NewService(pool),
		Tally:       tallySvc,
		Recon:       recon.NewService(pool),
		Onboarding:  onboarding.NewService(pool),
		Documents:   docs,
		Portal:      portalSvc,
		LLMSettings: llmSettings,
		Compliance:  compliance.NewService(pool),
		Push:        push.NewService(pool, tallySvc, recon.NewService(pool)),
		Payroll:     payroll.NewService(pool).UseDocuments(docs),
		TDS:         tds.NewService(pool, p.cfg.FVUDir).UseDocuments(docs),
		Liability:   liability.NewService(pool),
		Prepare:     prepare.NewService(pool),
		Relay:       relay,
		Connectors:  connectors,
	}
	p.http = &http.Server{
		Addr:              p.cfg.ListenAddr,
		Handler:           server.New(p.cfg, svc, web.Dist()),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		slog.Info("listening", "addr", p.cfg.ListenAddr, "mode", p.cfg.Mode)
		if err := p.http.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("http server stopped", "err", err)
			os.Exit(1)
		}
	}()
	return nil
}

func (p *program) Stop(service.Service) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if p.river != nil {
		if err := p.river.Stop(ctx); err != nil {
			slog.Error("stop scheduled sync", "err", err)
		}
	}
	return p.http.Shutdown(ctx)
}
