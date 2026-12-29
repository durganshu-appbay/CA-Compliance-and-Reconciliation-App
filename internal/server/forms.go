package server

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/companies"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/forms/prepare"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
)

// Prepared forms (plan 2.3): GSTR-1, GSTR-3B and PMT-06 prepared from the books.

func (h handlers) listPreparedForms(w http.ResponseWriter, r *http.Request) {
	id, ok := companyID(w, r)
	if !ok {
		return
	}
	list, err := h.Prepare.List(r.Context(), auth.UserFrom(r.Context()), id)
	if err != nil {
		prepareError(w, r, err)
		return
	}
	writeJSON(w, list)
}

func (h handlers) prepareForm(w http.ResponseWriter, r *http.Request) {
	id, ok := companyID(w, r)
	if !ok {
		return
	}
	var body struct{ Form, GSTIN, Period string }
	if !readJSON(w, r, &body) {
		return
	}
	d, err := h.Prepare.Prepare(r.Context(), auth.UserFrom(r.Context()), id, body.Form, body.GSTIN, body.Period)
	if err != nil {
		prepareError(w, r, err)
		return
	}
	writeJSON(w, d)
}

func (h handlers) getPreparedForm(w http.ResponseWriter, r *http.Request) {
	id, formID, ok := preparedIDs(w, r)
	if !ok {
		return
	}
	d, err := h.Prepare.Get(r.Context(), auth.UserFrom(r.Context()), id, formID)
	if err != nil {
		prepareError(w, r, err)
		return
	}
	writeJSON(w, d)
}

func (h handlers) setPreparedField(w http.ResponseWriter, r *http.Request) {
	id, formID, ok := preparedIDs(w, r)
	if !ok {
		return
	}
	var body struct {
		Key   string `json:"key"`
		Paise *int64 `json:"paise"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	if body.Paise == nil {
		http.Error(w, "paise is required", http.StatusBadRequest)
		return
	}
	d, err := h.Prepare.SetField(r.Context(), auth.UserFrom(r.Context()), id, formID, body.Key, *body.Paise)
	if err != nil {
		prepareError(w, r, err)
		return
	}
	writeJSON(w, d)
}

func (h handlers) sendPreparedForReview(w http.ResponseWriter, r *http.Request) {
	id, formID, ok := preparedIDs(w, r)
	if !ok {
		return
	}
	d, err := h.Prepare.SendForReview(r.Context(), auth.UserFrom(r.Context()), id, formID)
	if err != nil {
		prepareError(w, r, err)
		return
	}
	writeJSON(w, d)
}

// preparedFile sends the portal JSON as a download.
func (h handlers) preparedFile(w http.ResponseWriter, r *http.Request) {
	id, formID, ok := preparedIDs(w, r)
	if !ok {
		return
	}
	data, name, err := h.Prepare.File(r.Context(), auth.UserFrom(r.Context()), id, formID)
	if err != nil {
		prepareError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(data)
}

func preparedIDs(w http.ResponseWriter, r *http.Request) (int64, int64, bool) {
	id, ok := companyID(w, r)
	if !ok {
		return 0, 0, false
	}
	formID, err := strconv.ParseInt(chi.URLParam(r, "formID"), 10, 64)
	if err != nil || formID <= 0 {
		http.NotFound(w, r)
		return 0, 0, false
	}
	return id, formID, true
}

func prepareError(w http.ResponseWriter, r *http.Request, err error) {
	msg := strings.TrimPrefix(err.Error(), "prepare: ")
	switch {
	case errors.Is(err, companies.ErrNotFound):
		http.NotFound(w, r)
	case errors.Is(err, prepare.ErrBadRequest), errors.Is(err, prepare.ErrNotBlank):
		http.Error(w, msg, http.StatusBadRequest)
	case errors.Is(err, prepare.ErrNoBooks), errors.Is(err, prepare.ErrNotDraft), errors.Is(err, prepare.ErrBlanks),
		errors.Is(err, prepare.ErrNoFile):
		http.Error(w, msg, http.StatusConflict)
	default:
		serverError(w, r, "prepare", err)
	}
}
