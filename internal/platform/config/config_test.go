package config

import (
	"maps"
	"testing"
	"time"
)

// required holds the settings that have no default.
var required = map[string]string{
	"CA_DATABASE_URL":         "postgres://server",
	"CA_MIGRATE_DATABASE_URL": "postgres://owner",
}

// env returns a getenv over the required settings with extra ones added or overridden.
func env(extra map[string]string) func(string) string {
	m := maps.Clone(required)
	maps.Copy(m, extra)
	return func(k string) string { return m[k] }
}

func TestLoadDefaults(t *testing.T) {
	c, err := load(env(nil))
	if err != nil {
		t.Fatal(err)
	}
	if c.DatabaseURL != "postgres://server" || c.MigrateDatabaseURL != "postgres://owner" {
		t.Errorf("database URLs: %q, %q", c.DatabaseURL, c.MigrateDatabaseURL)
	}
	if c.TallyURL != "http://localhost:9000" {
		t.Errorf("TallyURL = %q", c.TallyURL)
	}
	if c.Mode != ModeOffline || c.ListenAddr != ":8080" || c.SessionTTL != 12*time.Hour || c.SecureCookies || c.TallySyncEvery != 0 {
		t.Errorf("unexpected defaults: %+v", c)
	}
}

func TestLoadWebModeUsesSecureCookies(t *testing.T) {
	c, err := load(env(map[string]string{"CA_MODE": "web"}))
	if err != nil {
		t.Fatal(err)
	}
	if !c.SecureCookies {
		t.Error("web mode must use secure cookies")
	}
}

func TestLoadTallySyncEvery(t *testing.T) {
	c, err := load(env(map[string]string{"CA_TALLY_SYNC_EVERY": "6h"}))
	if err != nil || c.TallySyncEvery != 6*time.Hour {
		t.Errorf("got %v, %v; want 6h", c.TallySyncEvery, err)
	}
}

func TestLoadRejects(t *testing.T) {
	cases := map[string]map[string]string{
		"missing database url": {"CA_DATABASE_URL": ""},
		"missing migrate url":  {"CA_MIGRATE_DATABASE_URL": ""},
		"unknown mode":         {"CA_MODE": "cloud"},
		"bad session ttl":      {"CA_SESSION_TTL": "forever"},
		"zero session ttl":     {"CA_SESSION_TTL": "0s"},
		"bad sync interval":    {"CA_TALLY_SYNC_EVERY": "daily"},
		"too short a sync":     {"CA_TALLY_SYNC_EVERY": "30s"},
	}
	for name, m := range cases {
		if _, err := load(env(m)); err == nil {
			t.Errorf("%s: want error", name)
		}
	}
}

func TestLoadLLMNeedsAModel(t *testing.T) {
	if _, err := load(env(map[string]string{"CA_LLM_URL": "http://gpu:8000"})); err == nil {
		t.Error("a model server without a model was accepted")
	}
	c, err := load(env(map[string]string{"CA_LLM_URL": "http://gpu:8000", "CA_LLM_MODEL": "test-model"}))
	if err != nil || c.LLMURL != "http://gpu:8000" || c.LLMModel != "test-model" {
		t.Errorf("config %+v, %v", c, err)
	}
}

func TestLoadSecretKey(t *testing.T) {
	if c, err := load(env(nil)); err != nil || c.SecretBox != nil {
		t.Errorf("unset: %v %v", c.SecretBox, err)
	}
	if c, err := load(env(map[string]string{"CA_SECRET_KEY": "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="})); err != nil || c.SecretBox == nil {
		t.Errorf("32 bytes: %v", err)
	}
	if _, err := load(env(map[string]string{"CA_SECRET_KEY": "too-short"})); err == nil {
		t.Error("a bad key was accepted")
	}
}
