package auth_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/database/dbtest"
)

const password = "a long test password"

func newService(t *testing.T) *auth.Service {
	t.Helper()
	return auth.NewService(dbtest.New(t), time.Hour)
}

func mustCreate(t *testing.T, s *auth.Service, email string, role auth.Role) auth.User {
	t.Helper()
	u, err := s.CreateUser(context.Background(), "Sharma & Co (test)", email, "Test User", role, password)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestLoginSucceedsAndAuthenticates(t *testing.T) {
	ctx := context.Background()
	s := newService(t)
	created := mustCreate(t, s, "ca@example.test", auth.RoleCA)

	token, u, err := s.Login(ctx, "CA@Example.test", password) // email is case-insensitive
	if err != nil {
		t.Fatal(err)
	}
	if u.ID != created.ID || u.Role != auth.RoleCA {
		t.Errorf("login returned %+v, want user %d with role ca", u, created.ID)
	}
	got, err := s.Authenticate(ctx, token)
	if err != nil || got.ID != created.ID {
		t.Errorf("Authenticate = %+v, %v", got, err)
	}
}

func TestLoginFails(t *testing.T) {
	ctx := context.Background()
	s := newService(t)
	mustCreate(t, s, "ca@example.test", auth.RoleCA)

	for name, c := range map[string][2]string{
		"wrong password": {"ca@example.test", "not the password"},
		"unknown email":  {"nobody@example.test", password},
	} {
		if _, _, err := s.Login(ctx, c[0], c[1]); !errors.Is(err, auth.ErrInvalidCredentials) {
			t.Errorf("%s: err = %v, want ErrInvalidCredentials", name, err)
		}
	}
}

func TestCreateUserRejectsUnknownRole(t *testing.T) {
	s := newService(t)
	if _, err := s.CreateUser(context.Background(), "Test Firm", "x@example.test", "X", auth.Role("owner"), password); err == nil {
		t.Error("want error for unknown role")
	}
}

func TestCreateUserAndLoginAreAudited(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.New(t)
	s := auth.NewService(pool, time.Hour)
	mustCreate(t, s, "ca@example.test", auth.RoleCA)
	token, _, err := s.Login(ctx, "ca@example.test", password)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Logout(ctx, token); err != nil {
		t.Fatal(err)
	}

	rows, err := pool.Query(ctx, `SELECT action FROM audit_log WHERE entity IN ('user', 'session') ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	var actions []string
	for rows.Next() {
		var a string
		if err := rows.Scan(&a); err != nil {
			t.Fatal(err)
		}
		actions = append(actions, a)
	}
	want := []string{"create", "login", "logout"}
	if len(actions) != len(want) {
		t.Fatalf("audit actions = %v, want %v", actions, want)
	}
	for i := range want {
		if actions[i] != want[i] {
			t.Errorf("audit actions = %v, want %v", actions, want)
		}
	}

	var leaked bool
	if err := pool.QueryRow(ctx, `SELECT bool_or(new_value::text LIKE '%argon2%') FROM audit_log`).Scan(&leaked); err != nil {
		t.Fatal(err)
	}
	if leaked {
		t.Error("password hash written to the audit log")
	}
}

func TestLogoutEndsSession(t *testing.T) {
	ctx := context.Background()
	s := newService(t)
	mustCreate(t, s, "ca@example.test", auth.RoleCA)
	token, _, _ := s.Login(ctx, "ca@example.test", password)

	if err := s.Logout(ctx, token); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Authenticate(ctx, token); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Errorf("after logout err = %v, want ErrUnauthenticated", err)
	}
}

func TestExpiredSessionIsRejected(t *testing.T) {
	ctx := context.Background()
	s := auth.NewService(dbtest.New(t), time.Millisecond)
	mustCreate(t, s, "ca@example.test", auth.RoleCA)
	token, _, err := s.Login(ctx, "ca@example.test", password)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	if _, err := s.Authenticate(ctx, token); !errors.Is(err, auth.ErrUnauthenticated) {
		t.Errorf("expired session err = %v, want ErrUnauthenticated", err)
	}
}

func TestUnknownTokenIsRejected(t *testing.T) {
	s := newService(t)
	for _, tok := range []string{"", "not-a-token", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"} {
		if _, err := s.Authenticate(context.Background(), tok); !errors.Is(err, auth.ErrUnauthenticated) {
			t.Errorf("token %q: err = %v, want ErrUnauthenticated", tok, err)
		}
	}
}

func TestRequireRole(t *testing.T) {
	ctx := context.Background()
	s := newService(t)
	mustCreate(t, s, "ca@example.test", auth.RoleCA)
	mustCreate(t, s, "trainee@example.test", auth.RoleTrainee)
	caToken, _, _ := s.Login(ctx, "ca@example.test", password)
	traineeToken, _, _ := s.Login(ctx, "trainee@example.test", password)

	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if auth.UserFrom(r.Context()).Role != auth.RoleCA {
			t.Error("handler reached without the CA user in context")
		}
		w.WriteHeader(http.StatusNoContent)
	})
	h := s.RequireSession(auth.RequireRole(auth.RoleCA)(ok))

	for name, c := range map[string]struct {
		token string
		want  int
	}{
		"ca approves":     {caToken, http.StatusNoContent},
		"trainee refused": {traineeToken, http.StatusForbidden},
		"no session":      {"", http.StatusUnauthorized},
		"bad session":     {"garbage", http.StatusUnauthorized},
	} {
		req := httptest.NewRequest(http.MethodPost, "/approve", nil)
		if c.token != "" {
			req.AddCookie(&http.Cookie{Name: auth.CookieName, Value: c.token})
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != c.want {
			t.Errorf("%s: status %d, want %d", name, rec.Code, c.want)
		}
	}
}
