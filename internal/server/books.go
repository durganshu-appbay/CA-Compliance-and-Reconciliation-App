package server

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/companies"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tally"
)

func (h handlers) tallyStatus(w http.ResponseWriter, r *http.Request) {
	id, ok := companyID(w, r)
	if !ok {
		return
	}
	st, err := h.Tally.Status(r.Context(), auth.UserFrom(r.Context()), id)
	if err != nil {
		tallyError(w, r, err)
		return
	}
	writeJSON(w, st)
}

func (h handlers) tallyCompanies(w http.ResponseWriter, r *http.Request) {
	id, ok := companyID(w, r)
	if !ok {
		return
	}
	list, err := h.Tally.OpenCompanies(r.Context(), auth.UserFrom(r.Context()), id)
	if err != nil {
		tallyError(w, r, err)
		return
	}
	type open struct {
		Name      string    `json:"name"`
		GUID      string    `json:"guid"`
		BooksFrom time.Time `json:"booksFrom"`
	}
	out := make([]open, len(list))
	for i, c := range list {
		out[i] = open{Name: c.Name, GUID: c.GUID, BooksFrom: c.BooksFrom}
	}
	writeJSON(w, out)
}

func (h handlers) tallyLink(w http.ResponseWriter, r *http.Request) {
	id, ok := companyID(w, r)
	if !ok {
		return
	}
	var body struct {
		GUID string `json:"guid"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	link, err := h.Tally.Link(r.Context(), auth.UserFrom(r.Context()), id, body.GUID)
	if err != nil {
		tallyError(w, r, err)
		return
	}
	writeJSON(w, link)
}

func (h handlers) tallySync(w http.ResponseWriter, r *http.Request) {
	id, ok := companyID(w, r)
	if !ok {
		return
	}
	var body struct {
		FY   string `json:"fy"`
		Kind string `json:"kind"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	res, err := h.Tally.Sync(r.Context(), auth.UserFrom(r.Context()), id, body.FY, body.Kind)
	if err != nil {
		tallyError(w, r, err)
		return
	}
	writeJSON(w, res)
}

func (h handlers) trialBalance(w http.ResponseWriter, r *http.Request) {
	id, ok := companyID(w, r)
	if !ok {
		return
	}
	tb, err := h.Tally.TrialBalance(r.Context(), auth.UserFrom(r.Context()), id, r.URL.Query().Get("fy"))
	if err != nil {
		tallyError(w, r, err)
		return
	}
	writeJSON(w, tb)
}

// bills lists the bills outstanding at the end of the day asOf (YYYY-MM-DD).
func (h handlers) bills(w http.ResponseWriter, r *http.Request) {
	id, ok := companyID(w, r)
	if !ok {
		return
	}
	asOf, err := time.Parse(time.DateOnly, r.URL.Query().Get("asOf"))
	if err != nil {
		http.Error(w, "asOf must be a date as YYYY-MM-DD", http.StatusBadRequest)
		return
	}
	list, err := h.Tally.Bills(r.Context(), auth.UserFrom(r.Context()), id, asOf.AddDate(0, 0, 1))
	if err != nil {
		tallyError(w, r, err)
		return
	}
	writeJSON(w, list)
}

func (h handlers) ledgerCategories(w http.ResponseWriter, r *http.Request) {
	id, ok := companyID(w, r)
	if !ok {
		return
	}
	ledgers, options, err := h.Tally.Ledgers(r.Context(), auth.UserFrom(r.Context()), id)
	if err != nil {
		tallyError(w, r, err)
		return
	}
	on, err := h.Tally.SuggestionsOn(r.Context(), auth.UserFrom(r.Context()).FirmID)
	if err != nil {
		tallyError(w, r, err)
		return
	}
	writeJSON(w, map[string]any{"ledgers": ledgers, "categories": options, "suggestions": on})
}

// suggestCategories queues the language model's suggestions for ledgers with no category.
func (h handlers) suggestCategories(w http.ResponseWriter, r *http.Request) {
	id, ok := companyID(w, r)
	if !ok {
		return
	}
	if err := h.Tally.RequestSuggestions(r.Context(), auth.UserFrom(r.Context()), id); err != nil {
		tallyError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent) // queued; the suggestions appear on the list when the job has run
}

func (h handlers) setLedgerCategory(w http.ResponseWriter, r *http.Request) {
	id, ok := companyID(w, r)
	if !ok {
		return
	}
	var body struct {
		Category string `json:"category"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	err := h.Tally.SetCategory(r.Context(), auth.UserFrom(r.Context()), id, chi.URLParam(r, "guid"), body.Category)
	if err != nil {
		tallyError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// tallyError maps the Tally service's errors to statuses with a message the user can act on.
// Messages about Tally's replies name no more than the user's own Tally shows them.
func tallyError(w http.ResponseWriter, r *http.Request, err error) {
	msg := strings.TrimPrefix(err.Error(), "tally: ")
	switch {
	case errors.Is(err, companies.ErrNotFound):
		http.NotFound(w, r)
	case errors.Is(err, tally.ErrBadYear), errors.Is(err, tally.ErrBadKind), errors.Is(err, tally.ErrNoCategory),
		errors.Is(err, tally.ErrNoLedger):
		http.Error(w, msg, http.StatusBadRequest)
	case errors.Is(err, tally.ErrNotLinked), errors.Is(err, tally.ErrAlreadyLinked), errors.Is(err, tally.ErrLinkedElsewhere),
		errors.Is(err, tally.ErrNeedFullSync), errors.Is(err, tally.ErrYearsMissing), errors.Is(err, tally.ErrNoLLM):
		http.Error(w, msg, http.StatusConflict)
	case errors.Is(err, tally.ErrUnreachable), errors.Is(err, tally.ErrNotOpen), strings.HasPrefix(err.Error(), "tally: "):
		http.Error(w, msg, http.StatusBadGateway)
	default:
		serverError(w, r, "tally", err)
	}
}
