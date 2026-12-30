package tally_test

import (
	"context"
	"testing"
	"time"

	"github.com/riverqueue/river"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/companies"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tally"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tally/tallytest"
)

func TestScheduledSyncReadsChangesForLinkedCompanies(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	e.link(t)
	e.sync(t, tally.Full)
	// A second company, not linked: nothing to sync.
	if _, err := companies.NewService(e.pool).Create(ctx, "Test Firm", "Unlinked Test Pvt Ltd", "AAACU1234Q", "27AAACU1234Q1Z5"); err != nil {
		t.Fatal(err)
	}

	e.fake.SetState(tallytest.Changed)
	if err := e.svc.SyncAllChanges(ctx, day("2026-06-15")); err != nil {
		t.Fatal(err)
	}
	if n := e.count(t, `SELECT count(*) FROM tally_syncs WHERE kind = 'changes' AND status = 'ok' AND started_by IS NULL
		AND fy = '2026-27' AND changed = 1 AND deleted = 1`); n != 1 {
		t.Errorf("%d scheduled changes syncs with 1 changed and 1 deleted, want 1", n)
	}

	// A year with no full sync is left for a person to start.
	if err := e.svc.SyncAllChanges(ctx, day("2027-06-15")); err != nil {
		t.Fatal(err)
	}
	if n := e.count(t, `SELECT count(*) FROM tally_syncs WHERE fy = '2027-28'`); n != 0 {
		t.Errorf("%d syncs of 2027-28, want none before its full sync", n)
	}
}

// River runs the job on the server's restricted role, so the grants on its tables are enough.
func TestSchedulerRunsTheJobThroughRiver(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	client, err := tally.NewScheduler(e.pool, e.svc, time.Hour, nil)
	if err != nil {
		t.Fatal(err)
	}
	events, cancel := client.Subscribe(river.EventKindJobCompleted, river.EventKindJobFailed)
	defer cancel()
	if err := client.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = client.Stop(ctx) }()

	if _, err := client.Insert(ctx, tally.ScheduledSyncArgs{}, nil); err != nil {
		t.Fatal(err)
	}
	select {
	case ev := <-events:
		if ev.Kind != river.EventKindJobCompleted {
			t.Errorf("the job ended with %s", ev.Kind)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the job did not run within 30 seconds")
	}
}
