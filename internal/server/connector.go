package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/connector"
)

// The Tally connector's API (web mode): it signs in with its token as a bearer token.

// connectorPoll is how long a connector's request for work waits for one.
const connectorPoll = 25 * time.Second

func (h handlers) connectorFirm(w http.ResponseWriter, r *http.Request) (int64, bool) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	firm, err := h.Connectors.Firm(r.Context(), token)
	if !ok || errors.Is(err, connector.ErrBadToken) {
		http.Error(w, "the connector's token is not valid", http.StatusUnauthorized)
		return 0, false
	}
	if err != nil {
		if r.Context().Err() == nil { // not just the connector going away
			serverError(w, r, "connector", err)
		}
		return 0, false
	}
	return firm, true
}

func (h handlers) connectorNext(w http.ResponseWriter, r *http.Request) {
	firm, ok := h.connectorFirm(w, r)
	if !ok {
		return
	}
	req, ok := h.Relay.Next(r.Context(), firm, connectorPoll)
	if !ok {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeJSON(w, req)
}

func (h handlers) connectorAnswer(w http.ResponseWriter, r *http.Request) {
	firm, ok := h.connectorFirm(w, r)
	if !ok {
		return
	}
	var a connector.Answer
	// Tally's answer to a full sync can be large.
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<20)).Decode(&a); err != nil {
		http.Error(w, "the answer is not readable", http.StatusBadRequest)
		return
	}
	if err := h.Relay.Answer(firm, chi.URLParam(r, "id"), a); err != nil {
		http.Error(w, "no such request is waiting", http.StatusNotFound)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
