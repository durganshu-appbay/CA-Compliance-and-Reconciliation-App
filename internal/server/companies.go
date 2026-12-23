package server

import (
	"errors"
	"net/http"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/companies"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
)

func (h handlers) createCompany(w http.ResponseWriter, r *http.Request) {
	var body struct {
		LegalName string   `json:"legalName"`
		PAN       string   `json:"pan"`
		GSTINs    []string `json:"gstins"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	c, err := h.Companies.CreateInFirm(r.Context(), auth.UserFrom(r.Context()), body.LegalName, body.PAN, body.GSTINs)
	if err != nil {
		companyError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	writeJSON(w, c)
}

func (h handlers) getCompany(w http.ResponseWriter, r *http.Request) {
	id, ok := companyID(w, r)
	if !ok {
		return
	}
	d, err := h.Companies.GetDetails(r.Context(), auth.UserFrom(r.Context()), id)
	if err != nil {
		companyError(w, r, err)
		return
	}
	writeJSON(w, d)
}

func (h handlers) updateCompany(w http.ResponseWriter, r *http.Request) {
	id, ok := companyID(w, r)
	if !ok {
		return
	}
	var d companies.Details
	if !readJSONLimit(w, r, &d, 256<<10) {
		return
	}
	d.ID = id
	saved, err := h.Companies.Update(r.Context(), auth.UserFrom(r.Context()), d)
	if err != nil {
		companyError(w, r, err)
		return
	}
	writeJSON(w, saved)
}

func (h handlers) listPeople(w http.ResponseWriter, r *http.Request) {
	people, err := h.Auth.ListPeople(r.Context(), auth.UserFrom(r.Context()).FirmID)
	if err != nil {
		serverError(w, r, "list people", err)
		return
	}
	writeJSON(w, people)
}

func (h handlers) listStates(w http.ResponseWriter, r *http.Request) {
	states, err := h.Companies.States(r.Context())
	if err != nil {
		serverError(w, r, "list states", err)
		return
	}
	writeJSON(w, states)
}

// companyError maps the companies package's errors to HTTP. Field errors are sent as JSON
// {"errors": {"field": "message"}} so the screen can show each next to its field.
func companyError(w http.ResponseWriter, r *http.Request, err error) {
	var verr companies.ValidationError
	switch {
	case errors.As(err, &verr):
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		writeJSON(w, map[string]any{"errors": verr})
	case errors.Is(err, companies.ErrNotFound):
		http.NotFound(w, r)
	case errors.Is(err, companies.ErrVersionConflict):
		http.Error(w, "Someone else changed these details. Reload to see their changes, then edit again.", http.StatusConflict)
	default:
		serverError(w, r, "company", err)
	}
}
