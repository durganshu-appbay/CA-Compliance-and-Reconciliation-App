package llm_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/llm"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/llm/llmtest"
)

func TestCheckURL(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		url     string
		offline bool
		ok      bool
	}{
		{"https://203.0.113.10/v1", false, true}, // a public (documentation) address
		{"http://203.0.113.10", false, false},    // http on the web
		{"http://localhost:8000", true, true},    // http to the same PC, offline
		{"http://127.0.0.1:8000", true, true},
		{"http://[::1]:8000", true, true},
		{"http://192.168.1.20:8000", true, false}, // http to another office PC
		{"https://192.168.1.20:8000", true, true}, // https to the office network, offline
		{"https://192.168.1.20:8000", false, false},
		{"https://10.0.0.5", false, false},
		{"https://169.254.169.254", false, false}, // cloud metadata
		{"https://100.64.0.1", false, false},
		{"https://[fd00::1]", false, false},
		{"https://[::ffff:10.0.0.1]", false, false},
		{"https://localhost", false, false},
		{"https://127.0.0.1", false, false},
		{"https://user:pass@203.0.113.10", false, false},
		{"https://203.0.113.10/?x=1", false, false},
		{"ftp://203.0.113.10", false, false},
		{"not a url", false, false},
	} {
		err := llm.CheckURL(ctx, c.url, c.offline)
		if (err == nil) != c.ok {
			t.Errorf("%s (offline %v): %v, want ok %v", c.url, c.offline, err, c.ok)
		}
	}
}

// Web mode checks the address on every connection, not only when saved.
func TestBlockedAtConnection(t *testing.T) {
	model := llmtest.New(func(string) string { return "ok" })
	defer model.Close()
	c := llm.NewWith(model.URL, "m", "", llm.Options{BlockPrivate: true})
	if _, err := c.Ask(context.Background(), llm.Prompt{Instruction: "x", Text: "y"}); err == nil || !errors.Is(err, llm.ErrInternalAddress) {
		t.Errorf("a loopback model server in web mode: %v", err)
	}
	if _, err := llm.NewWith(model.URL, "m", "", llm.Options{}).Ask(context.Background(), llm.Prompt{Instruction: "x", Text: "y"}); err != nil {
		t.Errorf("offline: %v", err)
	}
}

// A redirect is never followed: it could send the key to another host.
func TestRedirectsAreNotFollowed(t *testing.T) {
	var leaked bool
	other := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		leaked = strings.Contains(r.Header.Get("Authorization"), "invented-key")
	}))
	defer other.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, other.URL+"/v1/chat/completions", http.StatusTemporaryRedirect)
	}))
	defer redirect.Close()
	_, err := llm.New(redirect.URL, "m", "invented-key").Ask(context.Background(), llm.Prompt{Instruction: "x", Text: "y"})
	if err == nil || !strings.Contains(err.Error(), "307") || leaked {
		t.Errorf("redirect: %v (sent to the other host: %v)", err, leaked)
	}
}
