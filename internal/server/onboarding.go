package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/companies"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/onboarding"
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

// previewOnboarding shows which questions would appear with the unsaved answers in
// {"answers": {key: value}}. Nothing is saved; see onboarding.Service.Preview.
func (h handlers) previewOnboarding(w http.ResponseWriter, r *http.Request) {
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
	v, err := h.Onboarding.Preview(r.Context(), auth.UserFrom(r.Context()), id, body.Answers)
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

// getForms returns which forms apply to the company today (Indian time), from its answers.
func (h handlers) getForms(w http.ResponseWriter, r *http.Request) {
	id, ok := companyID(w, r)
	if !ok {
		return
	}
	v, err := h.Onboarding.Forms(r.Context(), auth.UserFrom(r.Context()), id, today())
	if err != nil {
		onboardingError(w, r, err)
		return
	}
	writeJSON(w, v)
}

// today is the current date in India, as a date at midnight UTC.
func today() time.Time {
	now := time.Now().In(time.FixedZone("IST", 5*60*60+30*60))
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
}

// getCalendar returns the company's compliance calendar for the current financial year.
func (h handlers) getCalendar(w http.ResponseWriter, r *http.Request) {
	id, ok := companyID(w, r)
	if !ok {
		return
	}
	v, err := h.Onboarding.Calendar(r.Context(), auth.UserFrom(r.Context()), id, today())
	if err != nil {
		onboardingError(w, r, err)
		return
	}
	writeJSON(w, v)
}

// recordFiling records a return as filed, with its acknowledgement number.
func (h handlers) recordFiling(w http.ResponseWriter, r *http.Request) {
	id, ok := companyID(w, r)
	if !ok {
		return
	}
	var f onboarding.Filing
	if !readJSON(w, r, &f) {
		return
	}
	if err := h.Onboarding.RecordFiling(r.Context(), auth.UserFrom(r.Context()), id, f, today()); err != nil {
		onboardingError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// getDocuments returns the documents to collect from the company (plan 1.6).
func (h handlers) getDocuments(w http.ResponseWriter, r *http.Request) {
	id, ok := companyID(w, r)
	if !ok {
		return
	}
	v, err := h.Onboarding.Documents(r.Context(), auth.UserFrom(r.Context()), id)
	if err != nil {
		onboardingError(w, r, err)
		return
	}
	writeJSON(w, v)
}
