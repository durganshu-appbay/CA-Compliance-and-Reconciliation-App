package server

import (
	"errors"
	"net/http"
	"strings"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/llmsettings"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
)

// AI model settings (Settings, admin only; enforced in the llmsettings service). The API key goes
// in only: no answer holds it.

func (h handlers) getLLMSettings(w http.ResponseWriter, r *http.Request) {
	v, err := h.LLMSettings.Get(r.Context(), auth.UserFrom(r.Context()))
	if err != nil {
		llmSettingsError(w, r, err)
		return
	}
	writeJSON(w, v)
}

func (h handlers) saveLLMSettings(w http.ResponseWriter, r *http.Request) {
	var in llmsettings.Input
	if !readJSON(w, r, &in) {
		return
	}
	v, err := h.LLMSettings.Save(r.Context(), auth.UserFrom(r.Context()), in)
	if err != nil {
		llmSettingsError(w, r, err)
		return
	}
	writeJSON(w, v)
}

func (h handlers) testLLMSettings(w http.ResponseWriter, r *http.Request) {
	v, err := h.LLMSettings.Test(r.Context(), auth.UserFrom(r.Context()))
	if err != nil {
		llmSettingsError(w, r, err)
		return
	}
	writeJSON(w, v)
}

func llmSettingsError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case writeFieldErrors(w, err):
	case errors.Is(err, llmsettings.ErrAdminOnly):
		http.Error(w, strings.TrimPrefix(err.Error(), "llmsettings: "), http.StatusForbidden)
	case errors.Is(err, llmsettings.ErrNoKeyBox):
		http.Error(w, strings.TrimPrefix(err.Error(), "llmsettings: "), http.StatusConflict)
	default:
		serverError(w, r, "llm settings", err)
	}
}
