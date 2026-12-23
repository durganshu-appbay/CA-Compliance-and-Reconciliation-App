// Package auth handles users, passwords, sessions and role checks.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/audit"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/dbgen"
)

// Role is a user's role in the CA firm.
type Role string

const (
	RoleCA      Role = "ca"      // approves forms and Tally pushes
	RoleManager Role = "manager" // reviews
	RoleTrainee Role = "trainee" // prepares
	RoleAdmin   Role = "admin"   // manages users and settings
)

func (r Role) valid() bool {
	return r == RoleCA || r == RoleManager || r == RoleTrainee || r == RoleAdmin
}

// User is a signed-in member of a CA firm.
type User struct {
	ID     int64  `json:"id"`
	FirmID int64  `json:"firmId"`
	Email  string `json:"email"`
	Name   string `json:"name"`
	Role   Role   `json:"role"`
}

var (
	ErrInvalidCredentials = errors.New("auth: invalid email or password")
	ErrUnauthenticated    = errors.New("auth: no valid session")
)

// Service manages users and sessions.
type Service struct {
	pool *pgxpool.Pool
	ttl  time.Duration
}

// NewService returns a Service whose sessions last ttl.
func NewService(pool *pgxpool.Pool, ttl time.Duration) *Service {
	return &Service{pool: pool, ttl: ttl}
}

// CreateUser adds a user to the named firm, creating the firm if it does not exist.
func (s *Service) CreateUser(ctx context.Context, firmName, email, name string, role Role, password string) (User, error) {
	if !role.valid() {
		return User{}, fmt.Errorf("unknown role %q", role)
	}
	hash, err := HashPassword(password)
	if err != nil {
		return User{}, err
	}
	var u User
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		firm, err := q.GetFirmByName(ctx, firmName)
		if errors.Is(err, pgx.ErrNoRows) {
			firm, err = q.CreateFirm(ctx, firmName)
			if err == nil {
				err = audit.Record(ctx, tx, audit.Entry{FirmID: firm.ID, Entity: "firm",
					EntityID: strconv.FormatInt(firm.ID, 10), Action: "create", New: map[string]any{"name": firm.Name}})
			}
		}
		if err != nil {
			return err
		}
		row, err := q.CreateUser(ctx, dbgen.CreateUserParams{
			FirmID: firm.ID, Email: strings.TrimSpace(email), Name: strings.TrimSpace(name),
			Role: string(role), PasswordHash: hash,
		})
		if err != nil {
			return err
		}
		u = toUser(row)
		return audit.Record(ctx, tx, audit.Entry{FirmID: u.FirmID, Entity: "user",
			EntityID: strconv.FormatInt(u.ID, 10), Action: "create", New: u})
	})
	if err != nil {
		return User{}, fmt.Errorf("create user: %w", err)
	}
	return u, nil
}

// dummyHash is checked when the email is unknown, so both failures take about the same time.
var dummyHash, _ = HashPassword("timing-equaliser-password")

// Login checks the password and starts a session. It returns the session token.
func (s *Service) Login(ctx context.Context, email, password string) (string, User, error) {
	row, err := dbgen.New(s.pool).GetUserByEmail(ctx, strings.TrimSpace(email))
	if errors.Is(err, pgx.ErrNoRows) {
		verifyPassword(dummyHash, password)
		return "", User{}, ErrInvalidCredentials
	}
	if err != nil {
		return "", User{}, err
	}
	if !verifyPassword(row.PasswordHash, password) || !row.Active {
		return "", User{}, ErrInvalidCredentials
	}

	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", User{}, err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	u := toUser(row)
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		err := dbgen.New(tx).CreateSession(ctx, dbgen.CreateSessionParams{
			TokenHash: hashToken(token), UserID: u.ID,
			ExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(s.ttl), Valid: true},
		})
		if err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{FirmID: u.FirmID, UserID: u.ID, Entity: "session",
			EntityID: strconv.FormatInt(u.ID, 10), Action: "login"})
	})
	if err != nil {
		return "", User{}, fmt.Errorf("login: %w", err)
	}
	return token, u, nil
}

// Authenticate returns the user of a live session.
func (s *Service) Authenticate(ctx context.Context, token string) (User, error) {
	if token == "" {
		return User{}, ErrUnauthenticated
	}
	row, err := dbgen.New(s.pool).GetSessionUser(ctx, hashToken(token))
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrUnauthenticated
	}
	if err != nil {
		return User{}, err
	}
	return toUser(row), nil
}

// Logout ends the session. Ending a session that does not exist is not an error.
func (s *Service) Logout(ctx context.Context, token string) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		userID, err := dbgen.New(tx).DeleteSession(ctx, hashToken(token))
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		var firmID int64
		if err := tx.QueryRow(ctx, `SELECT firm_id FROM users WHERE id = $1`, userID).Scan(&firmID); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{FirmID: firmID, UserID: userID, Entity: "session",
			EntityID: strconv.FormatInt(userID, 10), Action: "logout"})
	})
}

func hashToken(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

func toUser(r dbgen.User) User {
	return User{ID: r.ID, FirmID: r.FirmID, Email: r.Email, Name: r.Name, Role: Role(r.Role)}
}

// Person is a user as shown in pickers, without contact details.
type Person struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Role Role   `json:"role"`
}

// ListPeople returns the firm's active users by name.
func (s *Service) ListPeople(ctx context.Context, firmID int64) ([]Person, error) {
	rows, err := dbgen.New(s.pool).ListFirmUsers(ctx, firmID)
	if err != nil {
		return nil, err
	}
	out := make([]Person, len(rows))
	for i, r := range rows {
		out[i] = Person{ID: r.ID, Name: r.Name, Role: Role(r.Role)}
	}
	return out, nil
}
