// Package database opens the PostgreSQL pool and runs the embedded migrations: goose for the
// app's tables, then River's own migrator for its job queue tables (plan 2.7), which are then
// granted to ca_runtime.
package database

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib" // registers the "pgx" database/sql driver for goose
	"github.com/pressly/goose/v3"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"github.com/riverqueue/river/rivermigrate"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/db"
)

// Open connects to PostgreSQL and checks the connection.
func Open(ctx context.Context, url string) (*pgxpool.Pool, error) {
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}
	return pool, nil
}

// MigrateUp applies all pending migrations, the app's and River's.
func MigrateUp(ctx context.Context, url string) error {
	if err := withGoose(url, func(sqlDB *sql.DB) error { return goose.UpContext(ctx, sqlDB, "migrations") }); err != nil {
		return err
	}
	return withRiver(ctx, url, func(m *rivermigrate.Migrator[pgx.Tx], pool *pgxpool.Pool) error {
		if _, err := m.Migrate(ctx, rivermigrate.DirectionUp, nil); err != nil {
			return err
		}
		_, err := pool.Exec(ctx, riverGrants)
		return err
	})
}

// riverGrants lets the server's role use River's tables: River adds, takes, updates and prunes
// jobs. River's own migration record is read-only.
const riverGrants = `DO $$
DECLARE t text;
BEGIN
    FOR t IN SELECT tablename FROM pg_tables
             WHERE schemaname = current_schema() AND tablename LIKE 'river\_%' AND tablename <> 'river_migration' LOOP
        EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO ca_runtime', t);
    END LOOP;
    FOR t IN SELECT sequencename FROM pg_sequences
             WHERE schemaname = current_schema() AND sequencename LIKE 'river\_%' LOOP
        EXECUTE format('GRANT USAGE, SELECT ON SEQUENCE %I TO ca_runtime', t);
    END LOOP;
    GRANT SELECT ON river_migration TO ca_runtime;
END $$`

// MigrateDown rolls back the most recent migration.
func MigrateDown(ctx context.Context, url string) error {
	return withGoose(url, func(sqlDB *sql.DB) error { return goose.DownContext(ctx, sqlDB, "migrations") })
}

// MigrateReset rolls back every migration, River's first.
func MigrateReset(ctx context.Context, url string) error {
	err := withRiver(ctx, url, func(m *rivermigrate.Migrator[pgx.Tx], _ *pgxpool.Pool) error {
		_, err := m.Migrate(ctx, rivermigrate.DirectionDown, &rivermigrate.MigrateOpts{TargetVersion: -1})
		return err
	})
	if err != nil {
		return err
	}
	return withGoose(url, func(sqlDB *sql.DB) error { return goose.ResetContext(ctx, sqlDB, "migrations") })
}

func withRiver(ctx context.Context, url string, fn func(*rivermigrate.Migrator[pgx.Tx], *pgxpool.Pool) error) error {
	pool, err := Open(ctx, url)
	if err != nil {
		return err
	}
	defer pool.Close()
	m, err := rivermigrate.New(riverpgxv5.New(pool), nil)
	if err != nil {
		return err
	}
	if err := fn(m, pool); err != nil {
		return fmt.Errorf("migrate river: %w", err)
	}
	return nil
}

func withGoose(url string, fn func(*sql.DB) error) error {
	sqlDB, err := sql.Open("pgx", url)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer func() { _ = sqlDB.Close() }()
	goose.SetBaseFS(db.Migrations)
	if err := goose.SetDialect("postgres"); err != nil {
		return err
	}
	if err := fn(sqlDB); err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	return nil
}
