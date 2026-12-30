package server_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/config"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/llm/llmtest"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/secret"
)

// The AI model settings through the API: admin only; the API key never appears in an answer,
// the server's log or the audit log, whatever happens (saving, reading, testing, failing).
func TestTheAPIKeyNeverComesBackOut(t *testing.T) {
	const marker = "sk-INVENTED-api-key-4X8W"
	var logs bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	defer slog.SetDefault(prev)

	box, err := secret.ParseKey(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{5}, 32)))
	if err != nil {
		t.Fatal(err)
	}
	h, pool := newServerWithPool(t, config.Config{SessionTTL: time.Hour, Mode: config.ModeOffline, SecretBox: box})
	ctx := context.Background()
	if _, err := auth.NewService(pool, time.Hour).CreateUser(ctx, "Test Firm", "admin@example.test", "Test Admin", auth.RoleAdmin, password); err != nil {
		t.Fatal(err)
	}
	ca := login(t, h)
	admin := sessionCookie(t, do(h, http.MethodPost, "/api/login", `{"email":"admin@example.test","password":"`+password+`"}`))
	model := llmtest.New(func(string) string { return "OK" })
	defer model.Close()

	var answers []string
	call := func(method, path, body string, want int) {
		t.Helper()
		rec := do(h, method, path, body, admin)
		answers = append(answers, rec.Body.String())
		if rec.Code != want {
			t.Errorf("%s %s: %d %s, want %d", method, path, rec.Code, rec.Body, want)
		}
	}
	if rec := do(h, http.MethodGet, "/api/settings/llm", "", ca); rec.Code != http.StatusForbidden {
		t.Errorf("CA reads the settings: %d", rec.Code)
	}
	if rec := do(h, http.MethodPut, "/api/settings/llm", `{"url":"`+model.URL+`","model":"m","enabled":true,"key":"`+marker+`"}`, ca); rec.Code != http.StatusForbidden {
		t.Errorf("CA saves the settings: %d", rec.Code)
	}
	call(http.MethodPut, "/api/settings/llm", `{"provider":"Test","url":"`+model.URL+`","model":"m","enabled":true,"key":"`+marker+`"}`, http.StatusOK)
	call(http.MethodGet, "/api/settings/llm", "", http.StatusOK)
	call(http.MethodPost, "/api/settings/llm/test", "", http.StatusOK)
	if !strings.Contains(answers[len(answers)-1], `"ok":true`) {
		t.Errorf("test connection: %s", answers[len(answers)-1])
	}
	// A refused change, and a model server that has gone away.
	call(http.MethodPut, "/api/settings/llm", `{"url":"http://localhost:1","model":"m","enabled":true}`, http.StatusBadRequest)
	model.Close()
	call(http.MethodPost, "/api/settings/llm/test", "", http.StatusOK)
	if !strings.Contains(answers[len(answers)-1], `"ok":false`) {
		t.Errorf("test connection to a closed server: %s", answers[len(answers)-1])
	}
	if !strings.Contains(answers[1], `"keyLast4":"4X8W"`) || !strings.Contains(answers[1], `"keySaved":true`) {
		t.Errorf("read: %s", answers[1])
	}
	var audit string
	if err := pool.QueryRow(ctx, `SELECT coalesce(string_agg(new_value::text, ' '), '') FROM audit_log`).Scan(&audit); err != nil {
		t.Fatal(err)
	}
	for where, text := range map[string]string{"answers": strings.Join(answers, "\n"), "log": logs.String(), "audit log": audit} {
		if strings.Contains(text, marker) || strings.Contains(text, "INVENTED-api") {
			t.Errorf("the key is in the %s", where)
		}
	}
}
