// Package db holds the goose migrations and sqlc queries.
package db

import "embed"

// Migrations are embedded so the server binary can migrate its own database.
//
//go:embed migrations/*.sql
var Migrations embed.FS
