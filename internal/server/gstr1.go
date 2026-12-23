package server

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/companies"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/recon"
)

// maxUpload is the largest filed return accepted.
const maxUpload = 20 << 20

func (h handlers) listCompanies(w http.ResponseWriter, r *http.Request) {
	list, err := h.Companies.List(r.Context(), auth.UserFrom(r.Context()).FirmID)
	if err != nil {
		serverError(w, r, "list companies", err)
		return
	}
	writeJSON(w, list)
}

func (h handlers) tallyPull(w http.ResponseWriter, r *http.Request) {
	id, ok := companyID(w, r)
	if !ok {
		return
	}
	var body struct{ From, To string }
	if !readJSON(w, r, &body) {
		return
	}
	from, err1 := time.Parse(time.DateOnly, body.From)
	to, err2 := time.Parse(time.DateOnly, body.To)
	if err1 != nil || err2 != nil || to.Before(from) {
		http.Error(w, "from and to must be dates as YYYY-MM-DD, from not after to", http.StatusBadRequest)
		return
	}
	res, err := h.Tally.Pull(r.Context(), auth.UserFrom(r.Context()), id, from, to)
	if errors.Is(err, companies.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		// Tally errors are about reaching Tally or its reply; they hold no client data.
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	writeJSON(w, res)
}

func (h handlers) uploadFiled(w http.ResponseWriter, r *http.Request) {
	id, ok := companyID(w, r)
	if !ok || !requireJSON(w, r) {
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxUpload))
	if err != nil {
		http.Error(w, "the file is too large", http.StatusRequestEntityTooLarge)
		return
	}
	fr, err := h.Recon.UploadFiled(r.Context(), auth.UserFrom(r.Context()), id, data)
	if err != nil {
		reconError(w, r, err)
		return
	}
	writeJSON(w, fr)
}

func (h handlers) reconcile(w http.ResponseWriter, r *http.Request) {
	id, ok := companyID(w, r)
	if !ok {
		return
	}
	var body struct{ GSTIN, Period string }
	if !readJSON(w, r, &body) {
		return
	}
	res, err := h.Recon.Run(r.Context(), auth.UserFrom(r.Context()), id, body.GSTIN, body.Period)
	if err != nil {
		reconError(w, r, err)
		return
	}
	writeJSON(w, res)
}

func (h handlers) findings(w http.ResponseWriter, r *http.Request) {
	id, ok := companyID(w, r)
	if !ok {
		return
	}
	run, err := h.Recon.Latest(r.Context(), auth.UserFrom(r.Context()), id)
	if errors.Is(err, recon.ErrNoRun) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if err != nil {
		reconError(w, r, err)
		return
	}
	writeJSON(w, run)
}

// reconError maps recon's errors to HTTP statuses with a message the user can act on.
func reconError(w http.ResponseWriter, r *http.Request, err error) {
	msg := strings.TrimPrefix(err.Error(), "recon: ")
	switch {
	case errors.Is(err, companies.ErrNotFound):
		http.NotFound(w, r)
	case errors.Is(err, recon.ErrInvalidFile), errors.Is(err, recon.ErrGSTINNotCompanys), errors.Is(err, recon.ErrBadPeriod):
		http.Error(w, msg, http.StatusBadRequest)
	case errors.Is(err, recon.ErrNoFiledReturn), errors.Is(err, recon.ErrNoPull):
		http.Error(w, msg, http.StatusConflict)
	default:
		serverError(w, r, "reconcile", err)
	}
}

// companyID reads the {companyID} URL parameter. An invalid one is reported as not found.
func companyID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, "companyID"), 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return 0, false
	}
	return id, true
}

// requireJSON accepts only application/json bodies, which a cross-site form cannot send.
func requireJSON(w http.ResponseWriter, r *http.Request) bool {
	if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" {
		http.Error(w, "Content-Type must be application/json", http.StatusUnsupportedMediaType)
		return false
	}
	return true
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	return readJSONLimit(w, r, v, 4096)
}

// readJSONLimit reads a JSON body of at most limit bytes into v.
func readJSONLimit(w http.ResponseWriter, r *http.Request, v any, limit int64) bool {
	if !requireJSON(w, r) {
		return false
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit)).Decode(v); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return false
	}
	return true
}
