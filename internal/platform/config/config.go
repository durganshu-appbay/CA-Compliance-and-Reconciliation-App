// Package config reads the server settings from environment variables.
package config

import (
	"errors"
	"fmt"
	"os"
	"time"
)

// Mode says which deployment the server is running as.
type Mode string

const (
	ModeOffline Mode = "offline" // Windows app on the CA's PC, served over the office network
	ModeWeb     Mode = "web"     // cloud server behind an HTTPS proxy
)

// Config holds the server settings.
type Config struct {
	Mode               Mode
	DatabaseURL        string // the server's login (ca_server), with only ca_runtime's permissions
	MigrateDatabaseURL string // the table owner, used only to run migrations
	ListenAddr         string
	SessionTTL         time.Duration
	SecureCookies      bool   // true in web mode, where HTTPS is terminated by the proxy
	TallyURL           string // TallyPrime's HTTP server, reached directly in offline mode
	DocumentsDir       string // where uploaded documents are kept; the server refuses to start without it
}

// Load reads CA_MODE, CA_DATABASE_URL, CA_MIGRATE_DATABASE_URL, CA_LISTEN_ADDR, CA_SESSION_TTL
// CA_TALLY_URL and CA_DOCUMENTS_DIR.
func Load() (Config, error) { return load(os.Getenv) }

func load(getenv func(string) string) (Config, error) {
	c := Config{
		Mode:               Mode(orDefault(getenv("CA_MODE"), string(ModeOffline))),
		DatabaseURL:        getenv("CA_DATABASE_URL"),
		MigrateDatabaseURL: getenv("CA_MIGRATE_DATABASE_URL"),
		ListenAddr:         orDefault(getenv("CA_LISTEN_ADDR"), ":8080"),
		TallyURL:           orDefault(getenv("CA_TALLY_URL"), "http://localhost:9000"),
		DocumentsDir:       getenv("CA_DOCUMENTS_DIR"),
	}
	if c.Mode != ModeOffline && c.Mode != ModeWeb {
		return Config{}, fmt.Errorf("CA_MODE must be %q or %q", ModeOffline, ModeWeb)
	}
	if c.DatabaseURL == "" {
		return Config{}, errors.New("CA_DATABASE_URL is required")
	}
	if c.MigrateDatabaseURL == "" {
		return Config{}, errors.New("CA_MIGRATE_DATABASE_URL is required")
	}
	ttl, err := time.ParseDuration(orDefault(getenv("CA_SESSION_TTL"), "12h"))
	if err != nil || ttl <= 0 {
		return Config{}, errors.New("CA_SESSION_TTL must be a positive duration such as 12h")
	}
	c.SessionTTL = ttl
	c.SecureCookies = c.Mode == ModeWeb
	return c, nil
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}
