package tally_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/companies"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/database/dbtest"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tally"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tally/tallytest"
)

const tallyGUID = "6f6dba9d-b9fe-482f-b6bc-5e971f515371"

type env struct {
	pool *pgxpool.Pool
	user auth.User
	co   companies.Company
	fake *tallytest.Fake
	svc  *tally.Service
}

func setup(t *testing.T) env {
	t.Helper()
	ctx := context.Background()
	pool := dbtest.New(t)
	u, err := auth.NewService(pool, time.Hour).CreateUser(ctx, "Test Firm", "trainee@example.test", "Test Trainee",
		auth.RoleTrainee, "a long test password")
	if err != nil {
		t.Fatal(err)
	}
	c, err := companies.NewService(pool).Create(ctx, "Test Firm", "Test Softworks Pvt Ltd", "AAACS1234Q", "27AAACS1234Q1Z5")
	if err != nil {
		t.Fatal(err)
	}
	fake := tallytest.New()
	t.Cleanup(fake.Close)
	return env{pool: pool, user: u, co: c, fake: fake, svc: tally.NewService(pool, tally.NewClient(fake.URL))}
}

func (e env) link(t *testing.T) {
	t.Helper()
	if _, err := e.svc.Link(context.Background(), e.user, e.co.ID, tallyGUID); err != nil {
		t.Fatal(err)
	}
}

func (e env) sync(t *testing.T, kind string) tally.SyncResult {
	t.Helper()
	res, err := e.svc.Sync(context.Background(), e.user, e.co.ID, "2026-27", kind)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func (e env) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := e.pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestFullSyncStoresTheBooks(t *testing.T) {
	e := setup(t)
	e.link(t)
	res := e.sync(t, tally.Full)
	if res.Added != 19 || res.Changed != 0 || res.Deleted != 0 {
		t.Errorf("got %+v, want 19 added", res)
	}
	if n := e.count(t, `SELECT count(*) FROM tally_ledgers WHERE company_id = $1 AND deleted_at IS NULL`, e.co.ID); n != 22 {
		t.Errorf("%d ledgers stored, want 22", n)
	}
	if n := e.count(t, `SELECT count(*) FROM tally_groups WHERE company_id = $1`, e.co.ID); n != 29 {
		t.Errorf("%d groups stored, want 29", n)
	}
	if n := e.count(t, `SELECT count(*) FROM tally_stock_items WHERE company_id = $1`, e.co.ID); n != 1 {
		t.Errorf("%d stock items stored, want 1", n)
	}
	// Exact to the paisa: every voucher balances, and the books hold the imported totals.
	if n := e.count(t, `SELECT count(*) FROM (SELECT voucher_id FROM book_lines GROUP BY voucher_id
		HAVING sum(amount_paise) <> 0) x`); n != 0 {
		t.Errorf("%d vouchers do not balance", n)
	}
	if n := e.count(t, `SELECT sum(l.amount_paise) FROM book_lines l JOIN book_vouchers v ON v.id = l.voucher_id
		WHERE v.company_id = $1 AND l.ledger_name = 'Sales 18%'`, e.co.ID); n != 11300000 {
		t.Errorf("Sales 18%% credits %d paise, want 11300000 (Rs 1,13,000.00)", n)
	}
	if n := e.count(t, `SELECT count(*) FROM book_items`); n != 2 {
		t.Errorf("%d stock lines, want 2", n)
	}
	if n := e.count(t, `SELECT count(*) FROM book_bill_refs`); n != 16 {
		t.Errorf("%d bill references, want 16", n)
	}
	if n := e.count(t, `SELECT count(*) FROM book_vouchers WHERE place_of_supply = '29' AND party_gstin = '29AAACT5678R1Z2'`); n != 2 {
		t.Errorf("%d Karnataka sales with the customer's GSTIN, want 2", n)
	}

	// The same books again: nothing added, changed or deleted, and no old versions kept.
	again := e.sync(t, tally.Full)
	if again.Added != 0 || again.Changed != 0 || again.Deleted != 0 {
		t.Errorf("second full sync: %+v, want no changes", again)
	}
	if n := e.count(t, `SELECT count(*) FROM book_voucher_versions`); n != 0 {
		t.Errorf("%d versions kept, want 0", n)
	}
	if n := e.count(t, `SELECT count(*) FROM audit_log WHERE entity = 'tally_sync' AND action = 'sync'`); n != 2 {
		t.Errorf("%d syncs audited, want 2", n)
	}
}

func TestChangesSyncFindsAnAlteredAndADeletedVoucher(t *testing.T) {
	e := setup(t)
	e.link(t)
	e.sync(t, tally.Full)

	// In Tally, Sales 5 was altered (Rs 30,000 to Rs 32,000) and Payment 4 was deleted.
	e.fake.SetState(tallytest.Changed)
	res := e.sync(t, tally.Changes)
	if res.Added != 0 || res.Changed != 1 || res.Deleted != 1 {
		t.Errorf("got %+v, want 1 changed and 1 deleted", res)
	}
	if n := e.count(t, `SELECT l.amount_paise FROM book_lines l JOIN book_vouchers v ON v.id = l.voucher_id
		WHERE v.voucher_type = 'Sales' AND v.voucher_number = '5' AND l.ledger_name = 'Sales 18%'`); n != 3200000 {
		t.Errorf("Sales 5 now credits %d paise, want 3200000", n)
	}
	if n := e.count(t, `SELECT count(*) FROM book_vouchers WHERE deleted_at IS NOT NULL
		AND voucher_type = 'Payment' AND voucher_number = '4'`); n != 1 {
		t.Error("Payment 4 is not marked deleted")
	}
	// Both old versions are kept, with their lines.
	if n := e.count(t, `SELECT count(*) FROM book_voucher_versions WHERE reason = 'changed'
		AND data->'lines' @> '[{"ledger": "Sales 18%", "amountPaise": 3000000}]'`); n != 1 {
		t.Error("the old Sales 5 (Rs 30,000) was not kept")
	}
	if n := e.count(t, `SELECT count(*) FROM book_voucher_versions WHERE reason = 'deleted'
		AND data->'voucher'->>'voucher_number' = '4'`); n != 1 {
		t.Error("the deleted Payment 4 was not kept")
	}

	// Nothing more changed in Tally: a second changes sync finds nothing.
	again := e.sync(t, tally.Changes)
	if again.Added != 0 || again.Changed != 0 || again.Deleted != 0 {
		t.Errorf("second changes sync: %+v, want no changes", again)
	}
}

func TestSyncRefusals(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	if _, err := e.svc.Sync(ctx, e.user, e.co.ID, "2026-27", tally.Full); !errors.Is(err, tally.ErrNotLinked) {
		t.Errorf("sync before linking: got %v, want ErrNotLinked", err)
	}
	if _, err := e.svc.Link(ctx, e.user, e.co.ID, "not-open"); !errors.Is(err, tally.ErrNotOpen) {
		t.Errorf("link to a company not open: got %v, want ErrNotOpen", err)
	}
	e.link(t)
	if _, err := e.svc.Link(ctx, e.user, e.co.ID, tallyGUID); !errors.Is(err, tally.ErrAlreadyLinked) {
		t.Errorf("second link: got %v, want ErrAlreadyLinked", err)
	}
	if _, err := e.svc.Sync(ctx, e.user, e.co.ID, "2026-27", tally.Changes); !errors.Is(err, tally.ErrNeedFullSync) {
		t.Errorf("changes before a full sync: got %v, want ErrNeedFullSync", err)
	}
	if _, err := e.svc.Sync(ctx, e.user, e.co.ID, "2026-2027", tally.Full); !errors.Is(err, tally.ErrBadYear) {
		t.Errorf("bad year: got %v, want ErrBadYear", err)
	}

	// Another firm's user cannot see or sync the company.
	other, err := auth.NewService(e.pool, time.Hour).CreateUser(ctx, "Other Firm", "ca@other.test", "Other CA",
		auth.RoleCA, "a long test password")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Sync(ctx, other, e.co.ID, "2026-27", tally.Full); !errors.Is(err, companies.ErrNotFound) {
		t.Errorf("other firm's sync: got %v, want ErrNotFound", err)
	}
	if _, err := e.svc.OpenCompanies(ctx, other, e.co.ID); !errors.Is(err, companies.ErrNotFound) {
		t.Errorf("other firm's company list: got %v, want ErrNotFound", err)
	}
}

func TestAFailedSyncIsRecorded(t *testing.T) {
	e := setup(t)
	e.link(t)
	e.fake.Close() // Tally is closed
	if _, err := e.svc.Sync(context.Background(), e.user, e.co.ID, "2026-27", tally.Full); !errors.Is(err, tally.ErrUnreachable) {
		t.Fatalf("got %v, want ErrUnreachable", err)
	}
	if n := e.count(t, `SELECT count(*) FROM tally_syncs WHERE status = 'failed' AND error <> ''`); n != 1 {
		t.Errorf("%d failed syncs recorded, want 1", n)
	}
	if n := e.count(t, `SELECT count(*) FROM book_vouchers`); n != 0 {
		t.Errorf("%d vouchers stored by a failed sync, want 0", n)
	}
}
