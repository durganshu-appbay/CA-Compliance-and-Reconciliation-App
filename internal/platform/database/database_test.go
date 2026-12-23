package database_test

import (
	"context"
	"testing"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/database"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/database/dbtest"
)

func TestMigrationsUpDownUp(t *testing.T) {
	ctx := context.Background()
	url := dbtest.NewURL(t)

	if err := database.MigrateUp(ctx, url); err != nil {
		t.Fatalf("up: %v", err)
	}
	if err := database.MigrateReset(ctx, url); err != nil {
		t.Fatalf("reset: %v", err)
	}
	if err := database.MigrateUp(ctx, url); err != nil {
		t.Fatalf("up again: %v", err)
	}
}

func TestAuditLogIsAppendOnly(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.New(t)

	var firmID int64
	if err := pool.QueryRow(ctx, `INSERT INTO firms (name) VALUES ('Test Firm') RETURNING id`).Scan(&firmID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx,
		`INSERT INTO audit_log (firm_id, entity, entity_id, action) VALUES ($1, 'test', '1', 'create')`, firmID); err != nil {
		t.Fatalf("insert should be allowed: %v", err)
	}

	for _, stmt := range []string{
		`UPDATE audit_log SET action = 'changed'`,
		`DELETE FROM audit_log`,
		`TRUNCATE audit_log`,
	} {
		if _, err := pool.Exec(ctx, stmt); err == nil {
			t.Errorf("%s: want error, got none", stmt)
		}
	}

	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action = 'create'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Errorf("audit rows = %d, want 1", n)
	}
}
