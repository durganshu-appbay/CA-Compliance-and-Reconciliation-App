package server

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/compliance"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
)

// Compliance values (Settings): every role sees them; a CA or manager proposes a new version;
// only a CA confirms one. Enforced in the compliance service.

func (h handlers) complianceValues(w http.ResponseWriter, r *http.Request) {
	v, err := h.Compliance.List(r.Context(), auth.UserFrom(r.Context()), time.Now())
	if err != nil {
		complianceError(w, r, err)
		return
	}
	writeJSON(w, v)
}

func (h handlers) complianceImpact(w http.ResponseWriter, r *http.Request) {
	var p compliance.Proposal
	if !readJSON(w, r, &p) {
		return
	}
	v, err := h.Compliance.Preview(r.Context(), auth.UserFrom(r.Context()), p)
	if err != nil {
		complianceError(w, r, err)
		return
	}
	writeJSON(w, v)
}

func (h handlers) complianceProposal(w http.ResponseWriter, r *http.Request) {
	var p compliance.Proposal
	if !readJSON(w, r, &p) {
		return
	}
	id, imp, err := h.Compliance.Propose(r.Context(), auth.UserFrom(r.Context()), p)
	if err != nil {
		complianceError(w, r, err)
		return
	}
	writeJSON(w, map[string]any{"id": id, "impact": imp})
}

func (h handlers) complianceConfirm(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "valueID"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if err := h.Compliance.Confirm(r.Context(), auth.UserFrom(r.Context()), id); err != nil {
		complianceError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func complianceError(w http.ResponseWriter, r *http.Request, err error) {
	msg := strings.TrimPrefix(err.Error(), "compliance: ")
	switch {
	case writeFieldErrors(w, err):
	case errors.Is(err, compliance.ErrNotFound):
		http.NotFound(w, r)
	case errors.Is(err, compliance.ErrCannotAdd), errors.Is(err, compliance.ErrCAOnly):
		http.Error(w, msg, http.StatusForbidden)
	case errors.Is(err, compliance.ErrNoValue):
		http.Error(w, msg, http.StatusConflict)
	default:
		serverError(w, r, "compliance", err)
	}
}
