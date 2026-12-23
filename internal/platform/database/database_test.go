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

// The trigger must stop even the table owner.
func TestAuditLogIsAppendOnly(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.NewOwner(t)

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

// The server's role may add and read audit rows but never change them or the table.
func TestRuntimeRoleCannotTamperWithAuditLog(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.New(t) // connects as the runtime role

	var role string
	if err := pool.QueryRow(ctx, `SELECT current_user`).Scan(&role); err != nil {
		t.Fatal(err)
	}
	if role != dbtest.RuntimeRole {
		t.Fatalf("test pool runs as %q, want %q", role, dbtest.RuntimeRole)
	}

	var firmID int64
	if err := pool.QueryRow(ctx, `INSERT INTO firms (name) VALUES ('Test Firm') RETURNING id`).Scan(&firmID); err != nil {
		t.Fatalf("runtime role should add firms: %v", err)
	}
	if _, err := pool.Exec(ctx,
		`INSERT INTO audit_log (firm_id, entity, entity_id, action) VALUES ($1, 'test', '1', 'create')`, firmID); err != nil {
		t.Fatalf("runtime role should add audit rows: %v", err)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_log`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("runtime role should read audit rows: n=%d err=%v", n, err)
	}

	for _, stmt := range []string{
		`UPDATE audit_log SET action = 'changed'`,
		`DELETE FROM audit_log`,
		`TRUNCATE audit_log`,
		`DROP TRIGGER audit_log_no_update_delete ON audit_log`,
		`ALTER TABLE audit_log DISABLE TRIGGER ALL`,
		`DROP TABLE audit_log`,
		`CREATE TABLE sneaky (id int)`,
	} {
		if _, err := pool.Exec(ctx, stmt); err == nil {
			t.Errorf("%s: want permission error, got none", stmt)
		}
	}
}
