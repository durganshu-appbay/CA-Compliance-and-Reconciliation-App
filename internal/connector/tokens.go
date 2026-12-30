package connector

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/audit"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/dbgen"
)

var (
	ErrBadToken   = errors.New("connector: the token is not valid")
	ErrNoSuchFirm = errors.New("connector: no such firm")
)

// Tokens are the connectors' sign-in tokens. Only their SHA-256 is stored.
type Tokens struct{ pool *pgxpool.Pool }

func NewTokens(pool *pgxpool.Pool) *Tokens { return &Tokens{pool: pool} }

// Create makes a token for a connector of the firm and returns it; it is shown only once.
func (t *Tokens) Create(ctx context.Context, firmName, name string) (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	err := pgx.BeginFunc(ctx, t.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		firm, err := q.FirmByName(ctx, firmName)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNoSuchFirm
		}
		if err != nil {
			return err
		}
		id, err := q.CreateConnectorToken(ctx, dbgen.CreateConnectorTokenParams{FirmID: firm, Name: name, TokenHash: hash(token)})
		if err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{FirmID: firm, Entity: "connector_token", EntityID: strconv.FormatInt(id, 10),
			Action: "create", New: map[string]string{"name": name}})
	})
	return token, err
}

// Firm returns the firm of a token that has not been revoked.
func (t *Tokens) Firm(ctx context.Context, token string) (int64, error) {
	if token == "" {
		return 0, ErrBadToken
	}
	row, err := dbgen.New(t.pool).ConnectorByToken(ctx, hash(token))
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrBadToken
	}
	return row.FirmID, err
}

func hash(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}
