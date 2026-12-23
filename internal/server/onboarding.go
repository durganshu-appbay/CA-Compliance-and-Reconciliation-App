package server

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/companies"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
)

func (h handlers) getOnboarding(w http.ResponseWriter, r *http.Request) {
	id, ok := companyID(w, r)
	if !ok {
		return
	}
	v, err := h.Onboarding.Get(r.Context(), auth.UserFrom(r.Context()), id)
	if err != nil {
		onboardingError(w, r, err)
		return
	}
	writeJSON(w, v)
}

// saveOnboarding sets or clears (null) the answers in {"answers": {key: value}}.
func (h handlers) saveOnboarding(w http.ResponseWriter, r *http.Request) {
	id, ok := companyID(w, r)
	if !ok {
		return
	}
	var body struct {
		Answers map[string]json.RawMessage `json:"answers"`
	}
	if !readJSONLimit(w, r, &body, 64<<10) {
		return
	}
	v, err := h.Onboarding.Save(r.Context(), auth.UserFrom(r.Context()), id, body.Answers)
	if err != nil {
		onboardingError(w, r, err)
		return
	}
	writeJSON(w, v)
}

func onboardingError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case writeFieldErrors(w, err):
	case errors.Is(err, companies.ErrNotFound):
		http.NotFound(w, r)
	default:
		serverError(w, r, "onboarding", err)
	}
}

// writeFieldErrors sends a 400 with {"errors": {field: message}} when err carries field
// errors, so the screen can show each message next to its field. It reports whether it did.
func writeFieldErrors(w http.ResponseWriter, err error) bool {
	var fe interface{ FieldErrors() map[string]string }
	if !errors.As(err, &fe) {
		return false
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusBadRequest)
	writeJSON(w, map[string]any{"errors": fe.FieldErrors()})
	return true
}
