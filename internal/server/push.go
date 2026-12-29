package server

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/companies"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/push"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tally"
)

// Push to Tally (plan 2.4): entries proposed by anyone, approved and pushed by the CA only.

func (h handlers) pushList(w http.ResponseWriter, r *http.Request) {
	id, ok := companyID(w, r)
	if !ok {
		return
	}
	v, err := h.Push.List(r.Context(), auth.UserFrom(r.Context()), id)
	if err != nil {
		pushError(w, r, err)
		return
	}
	writeJSON(w, v)
}

func (h handlers) pushPropose(w http.ResponseWriter, r *http.Request) {
	id, ok := companyID(w, r)
	if !ok {
		return
	}
	var body push.Proposal
	if !readJSON(w, r, &body) {
		return
	}
	pid, err := h.Push.Propose(r.Context(), auth.UserFrom(r.Context()), id, body)
	if err != nil {
		pushError(w, r, err)
		return
	}
	writeJSON(w, map[string]int64{"id": pid})
}

func (h handlers) pushPreview(w http.ResponseWriter, r *http.Request) {
	id, pid, ok := pushIDs(w, r)
	if !ok {
		return
	}
	x, err := h.Push.Preview(r.Context(), auth.UserFrom(r.Context()), id, pid)
	if err != nil {
		pushError(w, r, err)
		return
	}
	writeJSON(w, map[string]string{"xml": x})
}

func (h handlers) pushApprove(w http.ResponseWriter, r *http.Request) {
	id, pid, ok := pushIDs(w, r)
	if !ok {
		return
	}
	if err := h.Push.Approve(r.Context(), auth.UserFrom(r.Context()), id, pid); err != nil {
		pushError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h handlers) pushDiscard(w http.ResponseWriter, r *http.Request) {
	id, pid, ok := pushIDs(w, r)
	if !ok {
		return
	}
	if err := h.Push.Discard(r.Context(), auth.UserFrom(r.Context()), id, pid); err != nil {
		pushError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h handlers) pushSend(w http.ResponseWriter, r *http.Request) {
	id, pid, ok := pushIDs(w, r)
	if !ok {
		return
	}
	res, err := h.Push.Push(r.Context(), auth.UserFrom(r.Context()), id, pid)
	if err != nil {
		pushError(w, r, err)
		return
	}
	writeJSON(w, res)
}

func pushIDs(w http.ResponseWriter, r *http.Request) (int64, int64, bool) {
	id, ok := companyID(w, r)
	if !ok {
		return 0, 0, false
	}
	pid, err := strconv.ParseInt(chi.URLParam(r, "pushID"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return 0, 0, false
	}
	return id, pid, true
}

func pushError(w http.ResponseWriter, r *http.Request, err error) {
	msg := strings.TrimPrefix(err.Error(), "push: ")
	switch {
	case errors.Is(err, companies.ErrNotFound), errors.Is(err, push.ErrNotFound):
		http.NotFound(w, r)
	case errors.Is(err, push.ErrBadRequest):
		http.Error(w, msg, http.StatusBadRequest)
	case errors.Is(err, push.ErrCAOnly):
		http.Error(w, msg, http.StatusForbidden)
	case errors.Is(err, push.ErrState), errors.Is(err, tally.ErrNotLinked), errors.Is(err, tally.ErrNeedFullSync):
		http.Error(w, msg, http.StatusConflict)
	case errors.Is(err, push.ErrRefused), errors.Is(err, tally.ErrUnreachable), errors.Is(err, tally.ErrNotOpen),
		strings.HasPrefix(err.Error(), "tally: "), strings.HasPrefix(err.Error(), "push: "):
		http.Error(w, strings.TrimPrefix(msg, "tally: "), http.StatusBadGateway)
	default:
		serverError(w, r, "push", err)
	}
}
