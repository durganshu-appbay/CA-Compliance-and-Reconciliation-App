package connector_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/connector"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tally"
)

func post(ctx context.Context, rt http.RoundTripper, body string) (*http.Response, error) {
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "http://tally-connector", strings.NewReader(body))
	return rt.RoundTrip(req)
}

// A request no connector takes fails, and is dropped: a connector that starts later never sends
// it to Tally (it could be a push).
func TestUntakenRequestFailsAndIsDropped(t *testing.T) {
	r := connector.NewRelay(50 * time.Millisecond)
	ctx := tally.WithFirm(context.Background(), 1)
	if _, err := post(ctx, r, "<ENVELOPE/>"); !errors.Is(err, connector.ErrNotConnected) || !errors.Is(err, tally.ErrUnreachable) {
		t.Fatalf("err = %v", err)
	}
	if req, ok := r.Next(context.Background(), 1, 20*time.Millisecond); ok {
		t.Errorf("a dropped request was handed out: %+v", req)
	}
}

// Each firm's connector gets only its own firm's requests and answers only them.
func TestRequestsStayWithTheirFirm(t *testing.T) {
	r := connector.NewRelay(time.Second)
	done := make(chan error, 1)
	go func() {
		res, err := post(tally.WithFirm(context.Background(), 1), r, "<ENVELOPE>one</ENVELOPE>")
		if err == nil && res.StatusCode != http.StatusOK {
			err = errors.New(res.Status)
		}
		done <- err
	}()
	if _, ok := r.Next(context.Background(), 2, 100*time.Millisecond); ok {
		t.Fatal("firm 2 got firm 1's request")
	}
	req, ok := r.Next(context.Background(), 1, time.Second)
	if !ok || req.Body != "<ENVELOPE>one</ENVELOPE>" {
		t.Fatalf("firm 1: %+v %v", req, ok)
	}
	if err := r.Answer(2, req.ID, connector.Answer{Status: 200, Reply: "x"}); !errors.Is(err, connector.ErrNoSuchRequest) {
		t.Errorf("firm 2 answered: %v", err)
	}
	if err := r.Answer(1, req.ID, connector.Answer{Status: 200, Reply: "<RESPONSE/>"}); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Error(err)
	}
}

func TestRequestWithoutFirmIsRefused(t *testing.T) {
	if _, err := post(context.Background(), connector.NewRelay(time.Second), "x"); err == nil {
		t.Error("no error")
	}
}

func TestAgentNeedsHTTPSAndAToken(t *testing.T) {
	cases := map[string]connector.Agent{
		"plain http":     {App: "http://ca.example.in", Token: "t"},
		"no token":       {App: "https://ca.example.in"},
		"not an address": {App: "ca.example.in", Token: "t"},
	}
	for name, a := range cases {
		if err := a.Check(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	for _, ok := range []connector.Agent{{App: "https://ca.example.in", Token: "t"}, {App: "http://127.0.0.1:8080", Token: "t"}} {
		if err := ok.Check(); err != nil {
			t.Errorf("%s: %v", ok.App, err)
		}
	}
}
