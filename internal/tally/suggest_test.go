package tally_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/riverqueue/river"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/llm"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tally"
)

// fakeModel stands in for vLLM: it suggests TDS for a TDS ledger, answers nonsense otherwise,
// and keeps what it was sent.
type fakeModel struct {
	mu   sync.Mutex
	seen []string
}

func (f *fakeModel) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Messages []struct{ Role, Content string }
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	text := body.Messages[1].Content
	f.mu.Lock()
	f.seen = append(f.seen, text)
	f.mu.Unlock()
	answer := "banana"
	if strings.Contains(text, "TDS Payable") {
		answer = "tds."
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": answer}}}})
}

// The model's suggestions come through River's queue, only a known category is kept, a ledger
// with a category is not asked about, and the model never sees the company's or parties' names.
func TestSuggestedCategoriesComeThroughTheQueueMasked(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	e.link(t)
	e.sync(t, tally.Full)
	if err := e.svc.RequestSuggestions(ctx, e.user, e.co.ID); !errors.Is(err, tally.ErrNoLLM) {
		t.Fatalf("without a model: %v", err)
	}

	model := &fakeModel{}
	srv := httptest.NewServer(model)
	defer srv.Close()
	fixed := llm.New(srv.URL, "test-model", "")
	client, err := tally.NewScheduler(e.pool, e.svc, 0, func(context.Context, int64) (*llm.Client, error) { return fixed, nil })
	if err != nil {
		t.Fatal(err)
	}
	events, cancel := client.Subscribe(river.EventKindJobCompleted, river.EventKindJobFailed)
	defer cancel()
	if err := client.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = client.Stop(ctx) }()
	if err := e.svc.RequestSuggestions(ctx, e.user, e.co.ID); err != nil {
		t.Fatal(err)
	}
	select {
	case ev := <-events:
		if ev.Kind != river.EventKindJobCompleted {
			t.Fatalf("the job ended with %s", ev.Kind)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the job did not run within 30 seconds")
	}

	ledgers, _, err := e.svc.Ledgers(ctx, e.user, e.co.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range ledgers {
		want := ""
		if l.Name == "TDS Payable 194C" {
			want = "tds"
		}
		if l.Suggested != want || (l.Suggested != "" && l.Category != "") {
			t.Errorf("%s: suggested %q (category %q), want %q", l.Name, l.Suggested, l.Category, want)
		}
	}
	model.mu.Lock()
	defer model.mu.Unlock()
	if len(model.seen) == 0 || len(model.seen) > 3 {
		t.Errorf("the model was asked %d times; only ledgers with no category are asked about", len(model.seen))
	}
	for _, s := range model.seen {
		for _, leak := range []string{"Test Softworks", "Paper Supplies", "AAACS1234Q", "194"} {
			if strings.Contains(s, leak) {
				t.Errorf("the model saw %q in %q", leak, s)
			}
		}
	}
}
