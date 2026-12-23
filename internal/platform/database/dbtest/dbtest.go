// Package dbtest gives each test its own migrated PostgreSQL database.
package dbtest

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/url"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/database"
)

// EnvVar names the connection URL of a role that may create databases.
const EnvVar = "CA_TEST_DATABASE_URL"

// NewURL creates an empty database, drops it when the test ends, and returns its URL.
// The test fails if EnvVar is not set: database tests are never skipped silently.
func NewURL(t *testing.T) string {
	t.Helper()
	adminURL := os.Getenv(EnvVar)
	if adminURL == "" {
		t.Fatalf("%s is not set; database tests need a PostgreSQL role with CREATEDB", EnvVar)
	}
	ctx := context.Background()

	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	name := "ca_test_" + hex.EncodeToString(b)

	admin, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatalf("connect to test server: %v", err)
	}
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatalf("create test database: %v", err)
	}
	t.Cleanup(func() {
		_, _ = admin.Exec(ctx, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
		_ = admin.Close(ctx)
	})

	u, err := url.Parse(adminURL)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	return u.String()
}

// New creates a migrated test database and returns a pool connected to it.
func New(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dbURL := NewURL(t)
	ctx := context.Background()
	if err := database.MigrateUp(ctx, dbURL); err != nil {
		t.Fatal(err)
	}
	pool, err := database.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}
