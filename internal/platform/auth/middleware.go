package auth

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
)

// CookieName is the session cookie.
const CookieName = "ca_session"

type ctxKey struct{}

// UserFrom returns the signed-in user put in the context by RequireSession.
func UserFrom(ctx context.Context) User {
	u, _ := ctx.Value(ctxKey{}).(User)
	return u
}

// RequireSession rejects requests without a live session (401) and puts the user in the context.
func (s *Service) RequireSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var token string
		if c, err := r.Cookie(CookieName); err == nil {
			token = c.Value
		}
		u, err := s.Authenticate(r.Context(), token)
		if err != nil {
			if err != ErrUnauthenticated {
				slog.ErrorContext(r.Context(), "authenticate", "err", err)
			}
			http.Error(w, "not signed in", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, u)))
	})
}

// RequireRole rejects (403) users whose role is not one of roles. Use it after RequireSession.
func RequireRole(roles ...Role) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !slices.Contains(roles, UserFrom(r.Context()).Role) {
				http.Error(w, "your role cannot do this", http.StatusForbidden)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
