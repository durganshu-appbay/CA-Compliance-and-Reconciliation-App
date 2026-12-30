// Package server wires the HTTP routes: the JSON API under /api and the React app for everything else.
package server

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/companies"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/compliance"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/connector"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/documents"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/forms/prepare"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/liability"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/llmsettings"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/onboarding"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/payroll"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/config"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/portal"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/push"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/recon"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tally"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tds"
)

// Services are what the handlers call.
type Services struct {
	Auth       *auth.Service
	Companies  *companies.Service
	Tally      *tally.Service
	Recon      *recon.Service
	Onboarding *onboarding.Service
	Documents  *documents.Service
	Portal     *portal.Service
	Prepare    *prepare.Service
	Liability  *liability.Service
	TDS        *tds.Service
	Payroll    *payroll.Service
	Push       *push.Service
	// Relay and Connectors are set in web mode only: the Tally connector on the office PC
	// takes the firm's requests to TallyPrime from /api/connector.
	Relay       *connector.Relay
	Connectors  *connector.Tokens
	Compliance  *compliance.Service
	LLMSettings *llmsettings.Service
}

// New returns the server's HTTP handler. static holds the built React app (index.html at its root).
func New(cfg config.Config, svc Services, static fs.FS) http.Handler {
	h := handlers{cfg: cfg, Services: svc}
	r := chi.NewRouter()
	r.Use(middleware.Recoverer)

	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) })

	r.Route("/api", func(r chi.Router) {
		r.Post("/login", h.login)
		r.Post("/logout", h.logout)
		if svc.Relay != nil && svc.Connectors != nil {
			r.Get("/connector/next", h.connectorNext)
			r.Post("/connector/answer/{id}", h.connectorAnswer)
		}
		r.Group(func(r chi.Router) {
			r.Use(svc.Auth.RequireSession)
			r.Get("/me", h.me)
			r.Get("/companies", h.listCompanies)
			r.Post("/companies", h.createCompany)
			r.Get("/users", h.listPeople)
			r.Get("/gst-states", h.listStates)
			r.Get("/settings/llm", h.getLLMSettings)
			r.Put("/settings/llm", h.saveLLMSettings)
			r.Post("/settings/llm/test", h.testLLMSettings)
			r.Get("/compliance-values", h.complianceValues)
			r.Post("/compliance-values", h.complianceProposal)
			r.Post("/compliance-values/impact", h.complianceImpact)
			r.Post("/compliance-values/{valueID}/confirm", h.complianceConfirm)
			r.Route("/companies/{companyID}", func(r chi.Router) {
				r.Get("/", h.getCompany)
				r.Put("/", h.updateCompany)
				r.Get("/onboarding", h.getOnboarding)
				r.Patch("/onboarding", h.saveOnboarding)
				r.Post("/onboarding/preview", h.previewOnboarding)
				r.Get("/forms", h.getForms)
				r.Get("/calendar", h.getCalendar)
				r.Get("/documents", h.getDocuments)
				r.Get("/document-files", h.listDocumentFiles)
				r.Post("/document-files", h.uploadDocumentFile)
				r.Post("/document-files/{fileID}/replace", h.replaceDocumentFile)
				r.Delete("/document-files/{fileID}", h.removeDocumentFile)
				r.Get("/document-files/{fileID}/content", h.documentContent)
				r.Post("/filings", h.recordFiling)
				r.Get("/tally", h.tallyStatus)
				r.Get("/tally/companies", h.tallyCompanies)
				r.Post("/tally/link", h.tallyLink)
				r.Post("/tally/sync", h.tallySync)
				r.Get("/books/trial-balance", h.trialBalance)
				r.Get("/books/bills", h.bills)
				r.Get("/books/ledgers", h.ledgerCategories)
				r.Put("/books/ledgers/{guid}/category", h.setLedgerCategory)
				r.Post("/books/ledgers/suggest", h.suggestCategories)
				r.Get("/portal", h.portalData)
				r.Post("/portal/{readID}/gstr3b-check", h.checkGSTR3B)
				r.Get("/prepared-forms", h.listPreparedForms)
				r.Post("/prepared-forms", h.prepareForm)
				r.Get("/prepared-forms/{formID}", h.getPreparedForm)
				r.Post("/prepared-forms/{formID}/fields", h.setPreparedField)
				r.Post("/prepared-forms/{formID}/review", h.sendPreparedForReview)
				r.Get("/prepared-forms/{formID}/file", h.preparedFile)
				r.Post("/reconcile", h.reconcile)
				r.Get("/findings", h.findings)
				r.Get("/recon-runs", h.reconRuns)
				r.Get("/liabilities", h.liabilities)
				r.Get("/payroll", h.payrollMonth)
				r.Get("/payroll/ecr", h.payrollECR)
				r.Get("/payroll/esic", h.payrollESIC)
				r.Get("/payroll/esic-template", h.esicTemplate)
				r.Post("/payroll/esic-template", h.uploadESICTemplate)
				r.Put("/payroll/esic-template/match", h.matchESICTemplate)
				r.Get("/submission-results", h.submissionResults)
				r.Post("/submission-results", h.recordSubmissionResult)
				r.Get("/tds", h.tdsSettings)
				r.Put("/tds/ledgers/{guid}/section", h.tdsLedgerSection)
				r.Put("/tds/deductor", h.tdsDeductor)
				r.Put("/tds/challans/{guid}", h.tdsChallan)
				r.Get("/tds/statement", h.tdsStatement)
				r.Get("/tds/statement/file", h.tdsStatementFile)
				r.Post("/tds/statement/fvu", h.tdsValidate)
				r.Post("/tds/csi", h.tdsUploadCSI)
				r.Get("/push", h.pushList)
				r.Post("/push", h.pushPropose)
				r.Get("/push/{pushID}/preview", h.pushPreview)
				r.Post("/push/{pushID}/approve", h.pushApprove)
				r.Post("/push/{pushID}/discard", h.pushDiscard)
				r.Post("/push/{pushID}/send", h.pushSend)
			})
		})
	})

	r.NotFound(spa(static))
	return r
}

type handlers struct {
	cfg config.Config
	Services
}

func (h handlers) login(w http.ResponseWriter, r *http.Request) {
	if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" {
		http.Error(w, "Content-Type must be application/json", http.StatusUnsupportedMediaType)
		return
	}
	var body struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	token, u, err := h.Auth.Login(r.Context(), body.Email, body.Password)
	if errors.Is(err, auth.ErrInvalidCredentials) {
		http.Error(w, "email or password is incorrect", http.StatusUnauthorized)
		return
	}
	if err != nil {
		serverError(w, r, "login", err)
		return
	}
	h.setCookie(w, token, int(h.cfg.SessionTTL.Seconds()))
	writeJSON(w, u)
}

func (h handlers) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(auth.CookieName); err == nil {
		if err := h.Auth.Logout(r.Context(), c.Value); err != nil {
			serverError(w, r, "logout", err)
			return
		}
	}
	h.setCookie(w, "", -1)
	w.WriteHeader(http.StatusNoContent)
}

func (h handlers) me(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, auth.UserFrom(r.Context()))
}

func (h handlers) setCookie(w http.ResponseWriter, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: auth.CookieName, Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: h.cfg.SecureCookies,
	})
}

// spa serves files from the React build, and index.html for any other path so client-side routes work.
func spa(static fs.FS) http.HandlerFunc {
	files := http.FileServerFS(static)
	return func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			http.NotFound(w, r)
			return
		}
		p := strings.TrimPrefix(r.URL.Path, "/")
		if p != "" {
			if _, err := fs.Stat(static, p); err == nil {
				files.ServeHTTP(w, r)
				return
			}
		}
		index, err := fs.ReadFile(static, "index.html")
		if err != nil {
			http.Error(w, "the web app has not been built (run npm run build in web/)", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(index)
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// serverError logs the error (never request bodies or client data) and returns 500.
func serverError(w http.ResponseWriter, r *http.Request, op string, err error) {
	slog.ErrorContext(r.Context(), op, "err", err)
	http.Error(w, "internal error", http.StatusInternalServerError)
}
