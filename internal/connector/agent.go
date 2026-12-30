package connector

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Agent is the connector on the PC with TallyPrime: it takes its firm's requests from the app,
// sends them to TallyPrime, and returns the answers. It logs counts and errors, never contents.
type Agent struct {
	App      string // the app's address, such as https://ca.example.in
	Token    string
	TallyURL string // TallyPrime's HTTP server, such as http://localhost:9000
	Log      *slog.Logger

	app   *http.Client // to the app; a request waits up to the server's long poll
	tally *http.Client // to TallyPrime; a full sync can take minutes
}

// ErrNotHTTPS is returned for an app address that is not HTTPS (plain HTTP only to this PC).
var ErrNotHTTPS = errors.New("connector: the app's address must start with https://")

// Check checks the settings before the agent runs.
func (a *Agent) Check() error {
	u, err := url.Parse(a.App)
	if err != nil || u.Host == "" {
		return fmt.Errorf("connector: the app's address %q is not a web address", a.App)
	}
	secure := u.Scheme == "https" || (u.Scheme == "http" && isLoopback(u.Hostname())) // plain HTTP only to this PC
	if !secure {
		return ErrNotHTTPS
	}
	if a.Token == "" {
		return errors.New("connector: the token is missing; make one with server create-connector-token")
	}
	return nil
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// Run takes and answers requests until ctx ends. When the app or the network fails it waits a
// little and tries again.
func (a *Agent) Run(ctx context.Context) error {
	if err := a.Check(); err != nil {
		return err
	}
	if a.Log == nil {
		a.Log = slog.Default()
	}
	a.app = &http.Client{Timeout: 2 * time.Minute}
	a.tally = &http.Client{Timeout: 5 * time.Minute}
	a.Log.Info("tally connector started", "app", a.App, "tally", a.TallyURL)
	for ctx.Err() == nil {
		if err := a.Once(ctx); err != nil && ctx.Err() == nil {
			a.Log.Warn("tally connector: will try again", "error", err)
			select {
			case <-time.After(5 * time.Second):
			case <-ctx.Done():
			}
		}
	}
	return nil
}

// Once takes one request, if one comes within the app's long poll, and answers it.
func (a *Agent) Once(ctx context.Context) error {
	if a.app == nil {
		a.app, a.tally = &http.Client{Timeout: 2 * time.Minute}, &http.Client{Timeout: 5 * time.Minute}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(a.App, "/")+"/api/connector/next", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+a.Token)
	res, err := a.app.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	switch res.StatusCode {
	case http.StatusNoContent:
		return nil
	case http.StatusOK:
	case http.StatusUnauthorized:
		return errors.New("the app refused the token; make a new one with server create-connector-token")
	default:
		return fmt.Errorf("the app answered HTTP %d", res.StatusCode)
	}
	var r Request
	if err := json.NewDecoder(res.Body).Decode(&r); err != nil {
		return fmt.Errorf("the app's request is not readable: %w", err)
	}
	return a.answer(ctx, r.ID, a.ask(ctx, r.Body))
}

// ask sends a request to TallyPrime.
func (a *Agent) ask(ctx context.Context, body string) Answer {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, a.TallyURL, strings.NewReader(body))
	if err != nil {
		return Answer{Error: err.Error()}
	}
	req.Header.Set("Content-Type", "text/xml")
	res, err := a.tally.Do(req)
	if err != nil {
		return Answer{Error: "TallyPrime is not reachable at " + a.TallyURL + "; open it with its HTTP server on"}
	}
	defer func() { _ = res.Body.Close() }()
	reply, err := io.ReadAll(res.Body)
	if err != nil {
		return Answer{Error: "reading TallyPrime's answer: " + err.Error()}
	}
	return Answer{Status: res.StatusCode, Reply: string(reply)}
}

func (a *Agent) answer(ctx context.Context, id string, ans Answer) error {
	body, err := json.Marshal(ans)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(a.App, "/")+"/api/connector/answer/"+url.PathEscape(id), bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+a.Token)
	req.Header.Set("Content-Type", "application/json")
	res, err := a.app.Do(req)
	if err != nil {
		return err
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusNoContent {
		return fmt.Errorf("the app did not take the answer (HTTP %d)", res.StatusCode)
	}
	return nil
}
