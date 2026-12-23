package config

import (
	"testing"
	"time"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoadDefaults(t *testing.T) {
	c, err := load(env(map[string]string{"CA_DATABASE_URL": "postgres://x"}))
	if err != nil {
		t.Fatal(err)
	}
	if c.Mode != ModeOffline || c.ListenAddr != ":8080" || c.SessionTTL != 12*time.Hour || c.SecureCookies {
		t.Errorf("unexpected defaults: %+v", c)
	}
}

func TestLoadWebModeUsesSecureCookies(t *testing.T) {
	c, err := load(env(map[string]string{"CA_DATABASE_URL": "postgres://x", "CA_MODE": "web"}))
	if err != nil {
		t.Fatal(err)
	}
	if !c.SecureCookies {
		t.Error("web mode must use secure cookies")
	}
}

func TestLoadRejects(t *testing.T) {
	cases := map[string]map[string]string{
		"missing database url": {},
		"unknown mode":         {"CA_DATABASE_URL": "postgres://x", "CA_MODE": "cloud"},
		"bad session ttl":      {"CA_DATABASE_URL": "postgres://x", "CA_SESSION_TTL": "forever"},
		"zero session ttl":     {"CA_DATABASE_URL": "postgres://x", "CA_SESSION_TTL": "0s"},
	}
	for name, m := range cases {
		if _, err := load(env(m)); err == nil {
			t.Errorf("%s: want error", name)
		}
	}
}
