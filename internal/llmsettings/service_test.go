package llmsettings_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/llmsettings"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/database/dbtest"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/secret"
)

const marker = "sk-INVENTED-test-key-7Q9Z" // an invented key; it must never come back out

type fixture struct {
	pool                  *pgxpool.Pool
	admin, ca, otherAdmin auth.User
	box                   *secret.Box
	model                 *httptest.Server
	gotKey                *atomic.Value
}

func setup(t *testing.T) fixture {
	t.Helper()
	ctx := context.Background()
	pool := dbtest.New(t)
	as := auth.NewService(pool, time.Hour)
	user := func(firm, email string, role auth.Role) auth.User {
		u, err := as.CreateUser(ctx, firm, email, "Test "+string(role), role, "a long test password")
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	box, err := secret.ParseKey(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{3}, 32)))
	if err != nil {
		t.Fatal(err)
	}
	got := &atomic.Value{}
	got.Store("")
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.Store(r.Header.Get("Authorization"))
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": "OK"}}}})
	}))
	t.Cleanup(model.Close)
	return fixture{pool: pool, box: box, model: model, gotKey: got,
		admin: user("Test Firm", "admin@example.test", auth.RoleAdmin), ca: user("Test Firm", "ca@example.test", auth.RoleCA),
		otherAdmin: user("Other Firm", "admin@other.test", auth.RoleAdmin)}
}

func key(s string) *string { return &s }

func TestOnlyAnAdmin(t *testing.T) {
	f := setup(t)
	s := llmsettings.NewService(f.pool, f.box, true, llmsettings.Fallback{})
	ctx := context.Background()
	if _, err := s.Get(ctx, f.ca); !errors.Is(err, llmsettings.ErrAdminOnly) {
		t.Errorf("CA reads: %v", err)
	}
	if _, err := s.Save(ctx, f.ca, llmsettings.Input{URL: f.model.URL}); !errors.Is(err, llmsettings.ErrAdminOnly) {
		t.Errorf("CA saves: %v", err)
	}
	if _, err := s.Test(ctx, f.ca); !errors.Is(err, llmsettings.ErrAdminOnly) {
		t.Errorf("CA tests: %v", err)
	}
}

func TestTheKeyIsSealedAndNeverReturned(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	s := llmsettings.NewService(f.pool, f.box, true, llmsettings.Fallback{})
	v, err := s.Save(ctx, f.admin, llmsettings.Input{Provider: "Test vLLM", URL: f.model.URL, Model: "test-model", Enabled: true, Key: key(marker)})
	if err != nil {
		t.Fatal(err)
	}
	out, _ := json.Marshal(v)
	if !v.KeySaved || v.KeyLast4 != "7Q9Z" || strings.Contains(string(out), marker) || v.InUse != "saved" {
		t.Errorf("view: %s", out)
	}
	var sealed []byte
	if err := f.pool.QueryRow(ctx, `SELECT key_sealed FROM llm_settings`).Scan(&sealed); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed, []byte(marker)) || bytes.Contains(sealed, []byte("INVENTED")) {
		t.Error("the key is stored in plain text")
	}
	res, err := s.Test(ctx, f.admin)
	if err != nil || !res.OK || f.gotKey.Load() != "Bearer "+marker {
		t.Errorf("test connection: %+v %v (key sent %v)", res, err, f.gotKey.Load() == "Bearer "+marker)
	}
	var audit string
	if err := f.pool.QueryRow(ctx, `SELECT string_agg(coalesce(old_value::text, '') || new_value::text, ' ') FROM audit_log WHERE entity = 'llm_settings'`).Scan(&audit); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(audit, marker) || strings.Contains(audit, "7Q9Z") || !strings.Contains(audit, `"key": "changed"`) {
		t.Errorf("audit: %s", audit)
	}

	// A changed address needs the key again: a saved key is never sent to a new host.
	moved := strings.Replace(f.model.URL, "127.0.0.1", "localhost", 1)
	var verr llmsettings.ValidationError
	if _, err := s.Save(ctx, f.admin, llmsettings.Input{URL: moved, Model: "test-model", Enabled: true}); !errors.As(err, &verr) || verr["key"] == "" {
		t.Errorf("address changed, key kept: %v", err)
	}
	if v, err := s.Save(ctx, f.admin, llmsettings.Input{URL: moved, Model: "test-model", Enabled: true, Key: key("")}); err != nil || v.KeySaved {
		t.Errorf("address changed, key cleared: %+v %v", v, err)
	}
	// Turned off: no client, nothing sent.
	if _, err := s.Save(ctx, f.admin, llmsettings.Input{URL: moved, Model: "test-model"}); err != nil {
		t.Fatal(err)
	}
	if c, err := s.ClientFor(ctx, f.admin.FirmID); c != nil || err != nil {
		t.Errorf("off: %v %v", c, err)
	}
}

func TestNoMasterKeyRefusesTheKey(t *testing.T) {
	f := setup(t)
	s := llmsettings.NewService(f.pool, nil, true, llmsettings.Fallback{})
	ctx := context.Background()
	if _, err := s.Save(ctx, f.admin, llmsettings.Input{URL: f.model.URL, Model: "m", Enabled: true, Key: key(marker)}); !errors.Is(err, llmsettings.ErrNoKeyBox) {
		t.Errorf("a key without a master key: %v", err)
	}
	if _, err := s.Save(ctx, f.admin, llmsettings.Input{URL: f.model.URL, Model: "m", Enabled: true}); err != nil {
		t.Errorf("no key at all: %v", err)
	}
}

func TestWebModeRefusesInternalAddresses(t *testing.T) {
	f := setup(t)
	s := llmsettings.NewService(f.pool, f.box, false, llmsettings.Fallback{})
	for _, url := range []string{f.model.URL, "https://10.0.0.5", "https://169.254.169.254", "http://203.0.113.10"} {
		var verr llmsettings.ValidationError
		if _, err := s.Save(context.Background(), f.admin, llmsettings.Input{URL: url, Model: "m", Enabled: true}); !errors.As(err, &verr) || verr["url"] == "" {
			t.Errorf("%s in web mode: %v", url, err)
		}
	}
}

// With nothing saved, the server's CA_LLM_* model is used; a firm's settings are its own.
func TestFallbackAndFirms(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	s := llmsettings.NewService(f.pool, f.box, true, llmsettings.Fallback{URL: f.model.URL, Model: "server-model"})
	if c, _ := s.ClientFor(ctx, f.admin.FirmID); c == nil || c.Model() != "server-model" {
		t.Errorf("nothing saved: %v", c)
	}
	if _, err := s.Save(ctx, f.admin, llmsettings.Input{URL: f.model.URL, Model: "firm-model", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if c, _ := s.ClientFor(ctx, f.admin.FirmID); c == nil || c.Model() != "firm-model" {
		t.Errorf("saved: %v", c)
	}
	if c, _ := s.ClientFor(ctx, f.otherAdmin.FirmID); c == nil || c.Model() != "server-model" {
		t.Errorf("the other firm: %v", c)
	}
	if v, _ := s.Get(ctx, f.otherAdmin); v.InUse != "server" || v.URL != "" {
		t.Errorf("the other firm's view: %+v", v)
	}
	off := llmsettings.NewService(f.pool, f.box, true, llmsettings.Fallback{})
	if c, _ := off.ClientFor(ctx, f.otherAdmin.FirmID); c != nil {
		t.Error("no settings and no server model: a client")
	}
}
