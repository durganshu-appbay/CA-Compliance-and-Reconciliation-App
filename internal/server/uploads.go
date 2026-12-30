package server

import (
	"errors"
	"net/http"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/companies"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/portal"
)

// The ESIC portal's template (Payroll tab) and what the portals said about the app's files.

func (h handlers) esicTemplate(w http.ResponseWriter, r *http.Request) {
	id, ok := companyID(w, r)
	if !ok {
		return
	}
	v, err := h.Payroll.ESICTemplate(r.Context(), auth.UserFrom(r.Context()), id)
	if err != nil {
		payrollError(w, r, err)
		return
	}
	writeJSON(w, v)
}

// uploadESICTemplate stores the blank template as a document, with the checks and audit of every upload.
func (h handlers) uploadESICTemplate(w http.ResponseWriter, r *http.Request) {
	id, ok := companyID(w, r)
	if !ok {
		return
	}
	name, data, ok := readUpload(w, r)
	if !ok {
		return
	}
	if _, err := h.Documents.Upload(r.Context(), auth.UserFrom(r.Context()), id, "ESIC_TEMPLATE", "", name, data); err != nil {
		documentError(w, r, err)
		return
	}
	h.esicTemplate(w, r)
}

func (h handlers) matchESICTemplate(w http.ResponseWriter, r *http.Request) {
	id, ok := companyID(w, r)
	if !ok {
		return
	}
	var body struct {
		Fingerprint string   `json:"fingerprint"`
		Fields      []string `json:"fields"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	v, err := h.Payroll.ConfirmESICMatch(r.Context(), auth.UserFrom(r.Context()), id, body.Fingerprint, body.Fields)
	if err != nil {
		payrollError(w, r, err)
		return
	}
	writeJSON(w, v)
}

func (h handlers) submissionResults(w http.ResponseWriter, r *http.Request) {
	id, ok := companyID(w, r)
	if !ok {
		return
	}
	v, err := h.Portal.Results(r.Context(), auth.UserFrom(r.Context()), id)
	if err != nil {
		resultsError(w, r, err)
		return
	}
	writeJSON(w, v)
}

func (h handlers) recordSubmissionResult(w http.ResponseWriter, r *http.Request) {
	id, ok := companyID(w, r)
	if !ok {
		return
	}
	var body portal.SubmissionResult
	if !readJSON(w, r, &body) {
		return
	}
	v, err := h.Portal.RecordResult(r.Context(), auth.UserFrom(r.Context()), id, body)
	if err != nil {
		resultsError(w, r, err)
		return
	}
	writeJSON(w, v)
}

func resultsError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case writeFieldErrors(w, err):
	case errors.Is(err, companies.ErrNotFound):
		http.NotFound(w, r)
	default:
		serverError(w, r, "submission results", err)
	}
}
