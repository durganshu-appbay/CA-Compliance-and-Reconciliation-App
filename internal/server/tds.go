package server

import (
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/companies"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tds"
)

// TDS (plan 2.3): settings, the quarterly statement Form 140 and its FVU check.

func (h handlers) tdsSettings(w http.ResponseWriter, r *http.Request) {
	id, ok := companyID(w, r)
	if !ok {
		return
	}
	v, err := h.TDS.Settings(r.Context(), auth.UserFrom(r.Context()), id, r.URL.Query().Get("fy"))
	if err != nil {
		tdsError(w, r, err)
		return
	}
	writeJSON(w, v)
}

func (h handlers) tdsLedgerSection(w http.ResponseWriter, r *http.Request) {
	id, ok := companyID(w, r)
	if !ok {
		return
	}
	var body struct{ Section string }
	if !readJSON(w, r, &body) {
		return
	}
	if err := h.TDS.SetLedgerSection(r.Context(), auth.UserFrom(r.Context()), id, chi.URLParam(r, "guid"), body.Section); err != nil {
		tdsError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h handlers) tdsDeductor(w http.ResponseWriter, r *http.Request) {
	id, ok := companyID(w, r)
	if !ok {
		return
	}
	var body tds.DeductorDetails
	if !readJSON(w, r, &body) {
		return
	}
	if err := h.TDS.SaveDeductor(r.Context(), auth.UserFrom(r.Context()), id, body); err != nil {
		tdsError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h handlers) tdsChallan(w http.ResponseWriter, r *http.Request) {
	id, ok := companyID(w, r)
	if !ok {
		return
	}
	var body tds.ChallanInput
	if !readJSON(w, r, &body) {
		return
	}
	if err := h.TDS.SaveChallan(r.Context(), auth.UserFrom(r.Context()), id, chi.URLParam(r, "guid"), body); err != nil {
		tdsError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h handlers) tdsStatement(w http.ResponseWriter, r *http.Request) {
	id, ok := companyID(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	v, _, err := h.TDS.Statement(r.Context(), auth.UserFrom(r.Context()), id, q.Get("fy"), q.Get("quarter"))
	if err != nil {
		tdsError(w, r, err)
		return
	}
	writeJSON(w, v)
}

// tdsStatementFile sends the Form 140 text file, to be validated with FVU before filing.
func (h handlers) tdsStatementFile(w http.ResponseWriter, r *http.Request) {
	id, ok := companyID(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	text, err := h.TDS.File(r.Context(), auth.UserFrom(r.Context()), id, q.Get("fy"), q.Get("quarter"))
	if err != nil {
		tdsError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=us-ascii")
	w.Header().Set("Content-Disposition", `attachment; filename="FORM140.txt"`)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = io.WriteString(w, text)
}

// tdsValidate runs FVU on the statement, with the quarter's uploaded challan file (.csi).
func (h handlers) tdsValidate(w http.ResponseWriter, r *http.Request) {
	id, ok := companyID(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	res, err := h.TDS.Validate(r.Context(), auth.UserFrom(r.Context()), id, q.Get("fy"), q.Get("quarter"))
	if err != nil {
		tdsError(w, r, err)
		return
	}
	writeJSON(w, res)
}

// tdsUploadCSI stores the quarter's challan file (.csi) as a document, with the same checks and
// audit as every upload; the file must be for the company's TAN.
func (h handlers) tdsUploadCSI(w http.ResponseWriter, r *http.Request) {
	id, ok := companyID(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	period, err := tds.CSIPeriod(q.Get("fy"), q.Get("quarter"))
	if err != nil {
		tdsError(w, r, err)
		return
	}
	name, data, ok := readUpload(w, r)
	if !ok {
		return
	}
	f, err := h.Documents.Upload(r.Context(), auth.UserFrom(r.Context()), id, "TDS_CSI", period, name, data)
	if err != nil {
		documentError(w, r, err)
		return
	}
	writeJSON(w, f)
}

func tdsError(w http.ResponseWriter, r *http.Request, err error) {
	msg := strings.TrimPrefix(err.Error(), "tds: ")
	switch {
	case errors.Is(err, companies.ErrNotFound):
		http.NotFound(w, r)
	case errors.Is(err, tds.ErrBadRequest):
		http.Error(w, msg, http.StatusBadRequest)
	case errors.Is(err, tds.ErrNoBooks), errors.Is(err, tds.ErrNotReady), errors.Is(err, tds.ErrNoFVU):
		http.Error(w, msg, http.StatusConflict)
	default:
		serverError(w, r, "tds", err)
	}
}
