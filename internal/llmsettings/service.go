// Package llmsettings keeps each firm's language-model settings (Settings, AI model): provider,
// address, model, on or off, and the API key, stored encrypted with the master key from
// CA_SECRET_KEY. Only an admin sees or changes them. The key is never sent back to the browser,
// logged or written to the audit log: the screen gets only whether one is saved and its last four
// characters. With nothing saved, the CA_LLM_* variables are used. Masking happens in the llm
// client for every provider and is not a setting.
package llmsettings

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/audit"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/dbgen"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/llm"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/secret"
)

var (
	ErrAdminOnly = errors.New("llmsettings: only an admin can see or change the AI model settings")
	ErrNoKeyBox  = errors.New("llmsettings: the API key cannot be saved: the server has no master key (CA_SECRET_KEY)")
)

// ValidationError maps a field to a message.
type ValidationError map[string]string

func (v ValidationError) Error() string { return "llmsettings: " + fmt.Sprint(map[string]string(v)) }

// FieldErrors lets the server send each message next to its field.
func (v ValidationError) FieldErrors() map[string]string { return v }

// Fallback is the server's own model settings (CA_LLM_URL, CA_LLM_MODEL, CA_LLM_API_KEY).
type Fallback struct{ URL, Model, Key string }

type Service struct {
	pool     *pgxpool.Pool
	box      *secret.Box
	offline  bool
	fallback Fallback
}

// NewService: box may be nil (no master key: a key cannot be saved); offline says the server runs
// as the offline app (http://localhost allowed; private addresses allowed).
func NewService(pool *pgxpool.Pool, box *secret.Box, offline bool, fallback Fallback) *Service {
	return &Service{pool: pool, box: box, offline: offline, fallback: fallback}
}

// View is the settings as the screen shows them. It never holds the key.
type View struct {
	Provider  string `json:"provider"`
	URL       string `json:"url"`
	Model     string `json:"model"`
	Enabled   bool   `json:"enabled"`
	KeySaved  bool   `json:"keySaved"`
	KeyLast4  string `json:"keyLast4"`
	UpdatedBy string `json:"updatedBy"`
	UpdatedAt string `json:"updatedAt"`
	// InUse says what the firm's suggestions use now: "saved", "server" (the CA_LLM_* variables,
	// with nothing saved) or "off".
	InUse       string `json:"inUse"`
	CanSaveKey  bool   `json:"canSaveKey"` // the server has a master key
	Offline     bool   `json:"offline"`
	ServerModel string `json:"serverModel"` // the CA_LLM_MODEL fallback's model name, "" if none
}

// Input is what the admin saves. Key nil keeps the saved key; "" removes it; otherwise it is the
// new key. A changed URL needs the key entered again (or removed).
type Input struct {
	Provider string  `json:"provider"`
	URL      string  `json:"url"`
	Model    string  `json:"model"`
	Enabled  bool    `json:"enabled"`
	Key      *string `json:"key"`
}

// Get returns the firm's settings (admin only).
func (s *Service) Get(ctx context.Context, u auth.User) (View, error) {
	if u.Role != auth.RoleAdmin {
		return View{}, ErrAdminOnly
	}
	row, err := dbgen.New(s.pool).GetLLMSettings(ctx, u.FirmID)
	v := View{CanSaveKey: s.box != nil, Offline: s.offline, ServerModel: s.fallback.Model}
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		v.InUse = "off"
		if s.fallback.URL != "" {
			v.InUse = "server"
		}
		return v, nil
	case err != nil:
		return View{}, err
	}
	v.Provider, v.URL, v.Model, v.Enabled = row.Provider, row.Url, row.Model, row.Enabled
	v.KeySaved, v.KeyLast4 = row.KeySealed != nil, row.KeyLast4
	v.UpdatedBy, v.UpdatedAt = row.UpdatedByName, row.UpdatedAt.Time.Format(time.RFC3339)
	v.InUse = "off"
	if row.Enabled {
		v.InUse = "saved"
	}
	return v, nil
}

// Save stores the firm's settings (admin only) and records the change, without the key, in the
// audit log.
func (s *Service) Save(ctx context.Context, u auth.User, in Input) (View, error) {
	if u.Role != auth.RoleAdmin {
		return View{}, ErrAdminOnly
	}
	in.Provider, in.URL, in.Model = strings.TrimSpace(in.Provider), strings.TrimSpace(in.URL), strings.TrimSpace(in.Model)
	in.URL = strings.TrimRight(in.URL, "/")
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		old, err := q.GetLLMSettings(ctx, u.FirmID)
		hadRow := err == nil
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		v := ValidationError{}
		if in.URL != "" {
			if err := llm.CheckURL(ctx, in.URL, s.offline); err != nil {
				v["url"] = strings.TrimPrefix(err.Error(), "llm: ")
			}
		}
		if in.Enabled && in.URL == "" {
			v["url"] = "is required to turn the model on"
		}
		if in.Enabled && in.Model == "" {
			v["model"] = "is required to turn the model on"
		}
		sealed, last4 := old.KeySealed, old.KeyLast4
		urlChanged := hadRow && old.Url != in.URL
		switch {
		case in.Key == nil && urlChanged && old.KeySealed != nil:
			v["key"] = "enter the API key again: the address changed (or clear it)"
		case in.Key != nil && strings.TrimSpace(*in.Key) == "":
			sealed, last4 = nil, ""
		case in.Key != nil:
			key := strings.TrimSpace(*in.Key)
			if s.box == nil {
				return ErrNoKeyBox
			}
			if sealed, err = s.box.Seal([]byte(key), keyContext(u.FirmID)); err != nil {
				return err
			}
			last4 = key[max(0, len(key)-4):]
		}
		if len(v) > 0 {
			return v
		}
		if err := q.SaveLLMSettings(ctx, dbgen.SaveLLMSettingsParams{FirmID: u.FirmID, Provider: in.Provider, Url: in.URL,
			Model: in.Model, Enabled: in.Enabled, KeySealed: sealed, KeyLast4: last4, UpdatedBy: u.ID}); err != nil {
			return err
		}
		keyChange := "unchanged"
		switch {
		case in.Key != nil && sealed == nil:
			keyChange = "removed"
		case in.Key != nil:
			keyChange = "changed"
		}
		var before any
		if hadRow {
			before = map[string]any{"provider": old.Provider, "url": old.Url, "model": old.Model, "enabled": old.Enabled, "keySaved": old.KeySealed != nil}
		}
		return audit.Record(ctx, tx, audit.Entry{FirmID: u.FirmID, UserID: u.ID, Entity: "llm_settings", EntityID: strconv.FormatInt(u.FirmID, 10),
			Action: "save", Old: before, New: map[string]any{"provider": in.Provider, "url": in.URL, "model": in.Model,
				"enabled": in.Enabled, "keySaved": sealed != nil, "key": keyChange}})
	})
	if err != nil {
		return View{}, err
	}
	return s.Get(ctx, u)
}

func keyContext(firmID int64) string { return "llm_settings:" + strconv.FormatInt(firmID, 10) }

// ClientFor is the firm's model client: its saved settings when there are some (nil when turned
// off), else the server's CA_LLM_* settings (nil when not set). It is an llm.Source.
func (s *Service) ClientFor(ctx context.Context, firmID int64) (*llm.Client, error) {
	row, err := dbgen.New(s.pool).GetLLMSettings(ctx, firmID)
	if errors.Is(err, pgx.ErrNoRows) {
		return llm.New(s.fallback.URL, s.fallback.Model, s.fallback.Key), nil
	}
	if err != nil {
		return nil, err
	}
	if !row.Enabled || row.Url == "" {
		return nil, nil
	}
	key := ""
	if row.KeySealed != nil {
		plain, err := s.box.Open(row.KeySealed, keyContext(firmID))
		if err != nil {
			return nil, err
		}
		key = string(plain)
	}
	return llm.NewWith(row.Url, row.Model, key, llm.Options{BlockPrivate: !s.offline}), nil
}

// TestResult is what "Test connection" found.
type TestResult struct {
	OK      bool   `json:"ok"`
	Message string `json:"message"`
}

// Test sends one invented sentence through the firm's client (masked like every call) and says
// whether the model answered (admin only). The answer itself is not shown or kept.
func (s *Service) Test(ctx context.Context, u auth.User) (TestResult, error) {
	if u.Role != auth.RoleAdmin {
		return TestResult{}, ErrAdminOnly
	}
	c, err := s.ClientFor(ctx, u.FirmID)
	if err != nil {
		return TestResult{Message: "The saved settings cannot be used: " + strings.TrimPrefix(err.Error(), "secret: ")}, nil
	}
	if c == nil {
		return TestResult{Message: "The AI model is off: nothing was sent."}, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	start := time.Now()
	answer, err := c.Ask(ctx, llm.Prompt{Instruction: "This is a connection test. Reply with the word OK.",
		Text: "Invented test text: Example Test Traders sold pens."})
	if err != nil {
		return TestResult{Message: strings.TrimPrefix(err.Error(), "llm: ")}, nil
	}
	if answer == "" {
		return TestResult{Message: "The model server answered, but with no text."}, nil
	}
	return TestResult{OK: true, Message: fmt.Sprintf("The model %s answered in %.1f seconds.", c.Model(), time.Since(start).Seconds())}, nil
}
