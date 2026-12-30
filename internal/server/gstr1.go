package server

import (
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/companies"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/liability"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/payroll"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/portal"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/recon"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tally"
)

func (h handlers) listCompanies(w http.ResponseWriter, r *http.Request) {
	list, err := h.Companies.List(r.Context(), auth.UserFrom(r.Context()).FirmID)
	if err != nil {
		serverError(w, r, "list companies", err)
		return
	}
	writeJSON(w, list)
}

func (h handlers) reconcile(w http.ResponseWriter, r *http.Request) {
	id, ok := companyID(w, r)
	if !ok {
		return
	}
	var body struct{ Pair, GSTIN, Period string }
	if !readJSON(w, r, &body) {
		return
	}
	if body.Pair == "" {
		body.Pair = "gstr1"
	}
	res, err := h.Recon.Run(r.Context(), auth.UserFrom(r.Context()), id, body.Pair, body.GSTIN, body.Period)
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
	q := r.URL.Query()
	run, err := h.Recon.Latest(r.Context(), auth.UserFrom(r.Context()), id, q.Get("pair"), q.Get("gstin"), q.Get("period"))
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
	case errors.Is(err, recon.ErrGSTINNotCompanys), errors.Is(err, recon.ErrBadPeriod), errors.Is(err, recon.ErrBadPair):
		http.Error(w, msg, http.StatusBadRequest)
	case errors.Is(err, recon.ErrNoFiledReturn), errors.Is(err, recon.ErrNoBooks), errors.Is(err, recon.ErrNoGSTR2B),
		errors.Is(err, recon.ErrNoFiledGSTR3B), errors.Is(err, recon.ErrGSTR3BNotChecked), errors.Is(err, recon.ErrNoPrepared), errors.Is(err, recon.ErrNoForm168),
		errors.Is(err, recon.ErrNoITR), errors.Is(err, tally.ErrYearsMissing):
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

// portalData lists what was read from the company's portal downloads.
func (h handlers) portalData(w http.ResponseWriter, r *http.Request) {
	id, ok := companyID(w, r)
	if !ok {
		return
	}
	reads, err := h.Portal.List(r.Context(), auth.UserFrom(r.Context()), id)
	if errors.Is(err, companies.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		serverError(w, r, "portal data", err)
		return
	}
	writeJSON(w, reads)
}

// reconRuns lists the latest run of each pair, GSTIN and month.
func (h handlers) reconRuns(w http.ResponseWriter, r *http.Request) {
	id, ok := companyID(w, r)
	if !ok {
		return
	}
	runs, err := h.Recon.Recent(r.Context(), auth.UserFrom(r.Context()), id)
	if err != nil {
		reconError(w, r, err)
		return
	}
	writeJSON(w, runs)
}

// liabilities is the liability ledger of a financial year (?fy=2026-27), with interest to
// ?asOf=YYYY-MM-DD (today when absent).
func (h handlers) liabilities(w http.ResponseWriter, r *http.Request) {
	id, ok := companyID(w, r)
	if !ok {
		return
	}
	asOf := time.Now()
	if a := r.URL.Query().Get("asOf"); a != "" {
		t, err := time.Parse("2006-01-02", a)
		if err != nil {
			http.Error(w, "asOf must be YYYY-MM-DD", http.StatusBadRequest)
			return
		}
		asOf = t
	}
	v, err := h.Liability.Get(r.Context(), auth.UserFrom(r.Context()), id, r.URL.Query().Get("fy"), asOf)
	switch {
	case errors.Is(err, companies.ErrNotFound):
		http.NotFound(w, r)
	case errors.Is(err, tally.ErrBadYear):
		http.Error(w, "fy must be a financial year such as 2026-27", http.StatusBadRequest)
	case errors.Is(err, liability.ErrNoBooks), errors.Is(err, liability.ErrNoRule):
		http.Error(w, strings.TrimPrefix(err.Error(), "liability: "), http.StatusConflict)
	case err != nil:
		serverError(w, r, "liabilities", err)
	default:
		writeJSON(w, v)
	}
}

// payrollMonth is a month's ECR and ESIC lines (?period=YYYY-MM).
func (h handlers) payrollMonth(w http.ResponseWriter, r *http.Request) {
	id, ok := companyID(w, r)
	if !ok {
		return
	}
	m, err := h.Payroll.Get(r.Context(), auth.UserFrom(r.Context()), id, r.URL.Query().Get("period"))
	if err != nil {
		payrollError(w, r, err)
		return
	}
	writeJSON(w, m)
}

func (h handlers) payrollECR(w http.ResponseWriter, r *http.Request) {
	id, ok := companyID(w, r)
	if !ok {
		return
	}
	period := r.URL.Query().Get("period")
	text, err := h.Payroll.ECRFile(r.Context(), auth.UserFrom(r.Context()), id, period)
	if err != nil {
		payrollError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="ECR-`+period+`.txt"`)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write([]byte(text))
}

func (h handlers) payrollESIC(w http.ResponseWriter, r *http.Request) {
	id, ok := companyID(w, r)
	if !ok {
		return
	}
	period := r.URL.Query().Get("period")
	data, err := h.Payroll.ESICFile(r.Context(), auth.UserFrom(r.Context()), id, period)
	if err != nil {
		payrollError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", `attachment; filename="ESIC-`+period+`.xlsx"`)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(data)
}

func payrollError(w http.ResponseWriter, r *http.Request, err error) {
	msg := strings.TrimPrefix(err.Error(), "payroll: ")
	switch {
	case writeFieldErrors(w, err):
	case errors.Is(err, companies.ErrNotFound):
		http.NotFound(w, r)
	case errors.Is(err, payroll.ErrBadPeriod):
		http.Error(w, msg, http.StatusBadRequest)
	case errors.Is(err, payroll.ErrNoRegister), errors.Is(err, payroll.ErrNoRate), errors.Is(err, payroll.ErrMatchESIC), errors.Is(err, payroll.ErrNoESICTemplate):
		http.Error(w, msg, http.StatusConflict)
	default:
		serverError(w, r, "payroll", err)
	}
}

// checkGSTR3B saves a person's check of the figures read from a filed GSTR-3B PDF.
func (h handlers) checkGSTR3B(w http.ResponseWriter, r *http.Request) {
	id, ok := companyID(w, r)
	if !ok {
		return
	}
	readID, err := strconv.ParseInt(chi.URLParam(r, "readID"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	var in portal.CheckInput
	if !readJSONLimit(w, r, &in, 256<<10) { // about 90 figures
		return
	}
	c, err := h.Portal.CheckGSTR3B(r.Context(), auth.UserFrom(r.Context()), id, readID, in)
	switch {
	case writeFieldErrors(w, err):
	case errors.Is(err, companies.ErrNotFound):
		http.NotFound(w, r)
	case err != nil:
		serverError(w, r, "gstr3b check", err)
	default:
		writeJSON(w, c)
	}
}
