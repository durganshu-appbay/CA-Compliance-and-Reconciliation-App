// Package llmtest runs a fake language model server with vLLM's chat completions API, for tests
// and tools/e2eserver: it answers by a fixed rule and never calls a real model.
package llmtest

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
)

// New starts a fake model server that answers each question with answer(the masked text).
func New(answer func(text string) string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []struct{ Role, Content string }
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Messages) < 2 {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{
			map[string]any{"message": map[string]string{"role": "assistant", "content": answer(body.Messages[1].Content)}},
		}})
	}))
}
