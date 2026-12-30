// Package config reads the server settings from environment variables.
package config

import (
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/secret"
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
	SecureCookies      bool          // true in web mode, where HTTPS is terminated by the proxy
	TallyURL           string        // TallyPrime's HTTP server, reached directly in offline mode
	DocumentsDir       string        // where uploaded documents are kept; the server refuses to start without it
	TallySyncEvery     time.Duration // how often linked companies sync their changes; 0: never (the default)
	FVUDir             string        // the government's TDS File Validation Utility (FVU 1.2); "": not set up
	LLMURL             string        // the language model's OpenAI-compatible server (vLLM); "": off
	LLMModel           string        // the model it serves, such as the Gemma 4 name vLLM was started with
	LLMKey             string        // its API key, if it has one
	// SecretBox encrypts secrets kept in the database (a firm's model API key) with CA_SECRET_KEY;
	// nil when it is not set: such secrets cannot then be saved.
	SecretBox *secret.Box
}

// Load reads CA_MODE, CA_DATABASE_URL, CA_MIGRATE_DATABASE_URL, CA_LISTEN_ADDR, CA_SESSION_TTL
// CA_TALLY_URL, CA_DOCUMENTS_DIR, CA_TALLY_SYNC_EVERY, CA_FVU_DIR, CA_LLM_URL, CA_LLM_MODEL,
// CA_LLM_API_KEY and CA_SECRET_KEY.
func Load() (Config, error) { return load(os.Getenv) }

func load(getenv func(string) string) (Config, error) {
	c := Config{
		Mode:               Mode(orDefault(getenv("CA_MODE"), string(ModeOffline))),
		DatabaseURL:        getenv("CA_DATABASE_URL"),
		MigrateDatabaseURL: getenv("CA_MIGRATE_DATABASE_URL"),
		ListenAddr:         orDefault(getenv("CA_LISTEN_ADDR"), ":8080"),
		TallyURL:           orDefault(getenv("CA_TALLY_URL"), "http://localhost:9000"),
		DocumentsDir:       getenv("CA_DOCUMENTS_DIR"),
		FVUDir:             getenv("CA_FVU_DIR"),
		LLMURL:             getenv("CA_LLM_URL"),
		LLMModel:           getenv("CA_LLM_MODEL"),
		LLMKey:             getenv("CA_LLM_API_KEY"),
	}
	if c.LLMURL != "" && c.LLMModel == "" {
		return Config{}, errors.New("CA_LLM_MODEL is required when CA_LLM_URL is set")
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
	if v := getenv("CA_TALLY_SYNC_EVERY"); v != "" {
		every, err := time.ParseDuration(v)
		if err != nil || every < time.Minute {
			return Config{}, errors.New("CA_TALLY_SYNC_EVERY must be a duration of at least 1m, such as 6h")
		}
		c.TallySyncEvery = every
	}
	box, err := secret.ParseKey(getenv("CA_SECRET_KEY"))
	if err != nil {
		return Config{}, err
	}
	c.SecretBox = box
	c.SecureCookies = c.Mode == ModeWeb
	return c, nil
}

func orDefault(v, def string) string {
	if v == "" {
		return def
	}
	return v
}
