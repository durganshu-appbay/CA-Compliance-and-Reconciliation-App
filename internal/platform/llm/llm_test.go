package llm_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/llm"
)

// Invented data only.
func TestMaskRemovesIdentifiersNamesAndNumbers(t *testing.T) {
	in := "Shree Test Traders Pvt Ltd (PAN AAACS1234Q, GSTIN 27AAACS1234Q1Z5) paid Rs 1,18,000.50 to paper supplies co on 02-04-2026; mail a@b.test"
	got := llm.Mask(in, []string{"Shree Test Traders Pvt Ltd", "Paper Supplies Co"})
	for _, leak := range []string{"Shree", "AAACS1234Q", "27AAACS", "1,18,000", "Paper", "paper", "2026", "a@b.test"} {
		if strings.Contains(got, leak) {
			t.Errorf("%q left in %q", leak, got)
		}
	}
	if want := "[NAME] (PAN [PAN], GSTIN [GSTIN]) paid Rs [NUMBER] to [NAME] on [NUMBER]-[NUMBER]-[NUMBER]; mail [EMAIL]"; got != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}

func TestMaskKeepsOrdinaryWords(t *testing.T) {
	if got := llm.Mask("Ledger: Office Rent, group Indirect Expenses", nil); got != "Ledger: Office Rent, group Indirect Expenses" {
		t.Errorf("got %q", got)
	}
}

// A fake model server stands in for vLLM: it sees only masked text.
func TestAskSendsOnlyMaskedText(t *testing.T) {
	var seen string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer k" {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		var body struct {
			Model    string
			Messages []struct{ Role, Content string }
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		seen = body.Model + "|" + body.Messages[0].Content + "|" + body.Messages[1].Content
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":" indirect_expense \n"}}]}`))
	}))
	defer srv.Close()
	c := llm.New(srv.URL+"/", "test-model", "k")
	got, err := c.Ask(context.Background(), llm.Prompt{Instruction: "Answer with a code.",
		Text: "Ledger: Rent to Ravi Test, PAN ABCPT1234Q, 50000", Names: []string{"Ravi Test"}})
	if err != nil || got != "indirect_expense" {
		t.Fatalf("answer %q, %v", got, err)
	}
	if seen != "test-model|Answer with a code.|Ledger: Rent to [NAME], PAN [PAN], [NUMBER]" {
		t.Errorf("the model saw %q", seen)
	}
}

func TestAskFailsWhenOffOrTheServerFails(t *testing.T) {
	var off *llm.Client
	if _, err := off.Ask(context.Background(), llm.Prompt{}); !errors.Is(err, llm.ErrOff) {
		t.Errorf("off: %v", err)
	}
	if llm.New("", "m", "") != nil {
		t.Error("a client without a URL is not off")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "x", 500) }))
	defer srv.Close()
	if _, err := llm.New(srv.URL, "m", "").Ask(context.Background(), llm.Prompt{Text: "x"}); err == nil {
		t.Error("a failing server gave an answer")
	}
}
