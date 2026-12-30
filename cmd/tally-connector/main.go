// Command tally-connector runs on the PC with TallyPrime when the app is used on the web (plan
// 2.1, CA_MODE=web). It takes the firm's requests to TallyPrime from the app over HTTPS, sends
// them to TallyPrime, and returns the answers; pushes the CA approved come the same way. It
// keeps nothing and logs no client data.
//
// Settings: CA_APP_URL (the app's https:// address), CA_CONNECTOR_TOKEN (from
// "server create-connector-token"), CA_TALLY_URL (default http://localhost:9000).
//
//	tally-connector                 run in the console
//	tally-connector service install (copies the shell's CA_* settings), then service start
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"

	"github.com/kardianos/service"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/connector"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "tally-connector:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	tallyURL := os.Getenv("CA_TALLY_URL")
	if tallyURL == "" {
		tallyURL = "http://localhost:9000"
	}
	p := &program{agent: &connector.Agent{App: os.Getenv("CA_APP_URL"), Token: os.Getenv("CA_CONNECTOR_TOKEN"), TallyURL: tallyURL}}
	if err := p.agent.Check(); err != nil {
		return err
	}
	env := map[string]string{}
	for _, kv := range os.Environ() {
		if k, v, ok := strings.Cut(kv, "="); ok && strings.HasPrefix(k, "CA_") {
			env[k] = v
		}
	}
	svc, err := service.New(p, &service.Config{
		Name:        "CATallyConnector",
		DisplayName: "CA Compliance Tally connector",
		Description: "Carries the CA Compliance web app's requests to TallyPrime on this PC.",
		EnvVars:     env,
	})
	if err != nil {
		return err
	}
	switch {
	case len(args) == 0:
		return svc.Run()
	case len(args) == 2 && args[0] == "service":
		return service.Control(svc, args[1])
	}
	return errors.New("usage: tally-connector [service install|uninstall|start|stop]")
}

type program struct {
	agent  *connector.Agent
	cancel context.CancelFunc
	done   chan struct{}
}

func (p *program) Start(service.Service) error {
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel, p.done = cancel, make(chan struct{})
	go func() {
		defer close(p.done)
		if err := p.agent.Run(ctx); err != nil {
			slog.Error("tally connector stopped", "error", err)
		}
	}()
	return nil
}

func (p *program) Stop(service.Service) error {
	p.cancel()
	<-p.done
	return nil
}
