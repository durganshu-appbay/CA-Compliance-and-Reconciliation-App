// Package llm is the one way the app calls the language model (plan 2.7: Gemma 4 on vLLM through
// its OpenAI-compatible API). Every text from client data is masked here before it is sent
// (rule 3). The model only suggests labels and mappings or reads text; code checks its answer and
// a person decides (rule 2). Nothing sent or received is logged.
package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// ErrOff is returned when no model is set up (CA_LLM_URL is not set).
var ErrOff = errors.New("llm: no language model is set up (CA_LLM_URL)")

// Client calls an OpenAI-compatible chat completions API, such as vLLM's.
type Client struct {
	url, model, key string
	http            *http.Client
}

// New returns a client for the server at url (such as http://gpu-host:8000) and the model it
// serves. key is sent as a bearer token when not "". A nil *Client is a client that is off.
func New(url, model, key string) *Client {
	if url == "" {
		return nil
	}
	// Redirects are never followed: a redirect could send the key to another host.
	return &Client{url: strings.TrimRight(url, "/"), model: model, key: key, http: &http.Client{Timeout: 2 * time.Minute,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

// Model is the model's name, recorded with what it suggested.
func (c *Client) Model() string {
	if c == nil {
		return ""
	}
	return c.model
}

// Prompt is one question. Instruction is the app's own fixed text and must hold no client data;
// Text holds client data and is masked, with Names (the client company's, its parties' and its
// people's names) removed too.
type Prompt struct {
	Instruction string
	Text        string
	Names       []string
}

// Ask sends the masked prompt and returns the model's answer.
func (c *Client) Ask(ctx context.Context, p Prompt) (string, error) {
	if c == nil {
		return "", ErrOff
	}
	body, err := json.Marshal(map[string]any{
		"model":       c.model,
		"temperature": 0,
		"messages": []map[string]string{
			{"role": "system", "content": p.Instruction},
			{"role": "user", "content": Mask(p.Text, p.Names)},
		},
	})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url+"/v1/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.key != "" {
		req.Header.Set("Authorization", "Bearer "+c.key)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("llm: the model server is not reachable: %w", err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("llm: the model server answered HTTP %d", res.StatusCode)
	}
	var out struct {
		Choices []struct {
			Message struct{ Content string } `json:"message"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(res.Body).Decode(&out); err != nil || len(out.Choices) == 0 {
		return "", errors.New("llm: the model server's answer is not readable")
	}
	return strings.TrimSpace(out.Choices[0].Message.Content), nil
}
