// Package audit writes to the append-only audit log.
package audit

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/dbgen"
)

// Entry is one change: who made it, to what, and the value before and after.
type Entry struct {
	FirmID   int64
	UserID   int64 // 0 when no user is signed in, such as the create-user command
	Entity   string
	EntityID string
	Action   string
	Old      any // nil when there was no previous value
	New      any // nil when the value was removed
}

// Record appends e to the audit log. Pass a transaction so the entry is saved with the change.
func Record(ctx context.Context, db dbgen.DBTX, e Entry) error {
	oldJSON, err := toJSON(e.Old)
	if err != nil {
		return err
	}
	newJSON, err := toJSON(e.New)
	if err != nil {
		return err
	}
	err = dbgen.New(db).InsertAuditEntry(ctx, dbgen.InsertAuditEntryParams{
		FirmID:   e.FirmID,
		UserID:   pgtype.Int8{Int64: e.UserID, Valid: e.UserID != 0},
		Entity:   e.Entity,
		EntityID: e.EntityID,
		Action:   e.Action,
		OldValue: oldJSON,
		NewValue: newJSON,
	})
	if err != nil {
		return fmt.Errorf("audit: %w", err)
	}
	return nil
}

func toJSON(v any) ([]byte, error) {
	if v == nil {
		return nil, nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("audit: %w", err)
	}
	return b, nil
}
