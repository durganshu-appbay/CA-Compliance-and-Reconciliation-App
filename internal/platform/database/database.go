// Package database opens the PostgreSQL pool and runs the embedded migrations.
package database

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib" // registers the "pgx" database/sql driver for goose
	"github.com/pressly/goose/v3"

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

// MigrateUp applies all pending migrations.
func MigrateUp(ctx context.Context, url string) error {
	return withGoose(url, func(sqlDB *sql.DB) error { return goose.UpContext(ctx, sqlDB, "migrations") })
}

// MigrateDown rolls back the most recent migration.
func MigrateDown(ctx context.Context, url string) error {
	return withGoose(url, func(sqlDB *sql.DB) error { return goose.DownContext(ctx, sqlDB, "migrations") })
}

// MigrateReset rolls back every migration.
func MigrateReset(ctx context.Context, url string) error {
	return withGoose(url, func(sqlDB *sql.DB) error { return goose.ResetContext(ctx, sqlDB, "migrations") })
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
