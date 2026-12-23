package audit_test

import (
	"context"
	"testing"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/audit"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/database/dbtest"
)

func TestRecordStoresOldAndNewValues(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.New(t)
	var firmID int64
	if err := pool.QueryRow(ctx, `INSERT INTO firms (name) VALUES ('Test Firm') RETURNING id`).Scan(&firmID); err != nil {
		t.Fatal(err)
	}

	err := audit.Record(ctx, pool, audit.Entry{
		FirmID: firmID, Entity: "company", EntityID: "7", Action: "update",
		Old: map[string]string{"legal_name": "Old Name Pvt Ltd"},
		New: map[string]string{"legal_name": "New Name Pvt Ltd"},
	})
	if err != nil {
		t.Fatal(err)
	}

	var oldName, newName string
	var hasUser bool
	err = pool.QueryRow(ctx, `SELECT old_value->>'legal_name', new_value->>'legal_name', user_id IS NOT NULL
		FROM audit_log WHERE entity = 'company' AND entity_id = '7'`).Scan(&oldName, &newName, &hasUser)
	if err != nil {
		t.Fatal(err)
	}
	if oldName != "Old Name Pvt Ltd" || newName != "New Name Pvt Ltd" || hasUser {
		t.Errorf("got old=%q new=%q hasUser=%v", oldName, newName, hasUser)
	}
}

func TestRecordAllowsMissingOldValue(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.New(t)
	var firmID int64
	if err := pool.QueryRow(ctx, `INSERT INTO firms (name) VALUES ('Test Firm') RETURNING id`).Scan(&firmID); err != nil {
		t.Fatal(err)
	}
	err := audit.Record(ctx, pool, audit.Entry{FirmID: firmID, Entity: "user", EntityID: "1", Action: "create", New: map[string]int{"id": 1}})
	if err != nil {
		t.Fatal(err)
	}
	var oldIsNull bool
	if err := pool.QueryRow(ctx, `SELECT old_value IS NULL FROM audit_log`).Scan(&oldIsNull); err != nil {
		t.Fatal(err)
	}
	if !oldIsNull {
		t.Error("old_value should be NULL when Old is nil")
	}
}
