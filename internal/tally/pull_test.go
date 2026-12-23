package tally_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/companies"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/database/dbtest"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tally"
)

func replay(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		file := "testdata/ledgers.xml"
		if strings.Contains(string(b), "CASalesVouchers") {
			file = "testdata/vouchers-202604.xml"
		}
		data, _ := os.ReadFile(file)
		_, _ = w.Write(data)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func setup(t *testing.T) (*pgxpool.Pool, auth.User, companies.Company) {
	t.Helper()
	ctx := context.Background()
	pool := dbtest.New(t)
	u, err := auth.NewService(pool, time.Hour).CreateUser(ctx, "Test Firm", "trainee@example.test", "Test Trainee",
		auth.RoleTrainee, "a long test password")
	if err != nil {
		t.Fatal(err)
	}
	c, err := companies.NewService(pool).Create(ctx, "Test Firm", "Shree Test Traders Pvt Ltd", "AAACS1234Q", "27AAACS1234Q1Z5")
	if err != nil {
		t.Fatal(err)
	}
	return pool, u, c
}

func TestPullStoresSalesVouchers(t *testing.T) {
	ctx := context.Background()
	pool, u, c := setup(t)
	s := tally.NewService(pool, tally.NewClient(replay(t)))

	res, err := s.Pull(ctx, u, c.ID, time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 4, 30, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if res.VoucherCount != 4 { // the cancelled INV-2604-005 is not stored
		t.Errorf("VoucherCount = %d, want 4", res.VoucherCount)
	}

	type row struct {
		number, fy, gstin, pos string
	}
	rows, err := pool.Query(ctx, `SELECT voucher_number, fy, party_gstin, place_of_supply FROM vouchers
		WHERE pull_id = $1 ORDER BY voucher_number`, res.PullID)
	if err != nil {
		t.Fatal(err)
	}
	var got []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.number, &r.fy, &r.gstin, &r.pos); err != nil {
			t.Fatal(err)
		}
		got = append(got, r)
	}
	want := []row{
		{"INV-2604-001", "2026-27", "29AABCK1234L1Z2", "29"},
		{"INV-2604-002", "2026-27", "27AAFFP5678M1Z9", "27"},
		{"INV-2604-003", "2026-27", "", "27"},
		{"INV-2604-004", "2026-27", "", "24"},
	}
	if len(got) != len(want) {
		t.Fatalf("vouchers = %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("voucher %d = %+v, want %+v", i, got[i], want[i])
		}
	}

	// Lines of INV-2604-002 are classified from the ledger masters.
	lrows, err := pool.Query(ctx, `SELECT l.kind, l.rate_bp, l.amount_paise FROM voucher_lines l
		JOIN vouchers v ON v.id = l.voucher_id WHERE v.pull_id = $1 AND v.voucher_number = 'INV-2604-002' ORDER BY l.id`, res.PullID)
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for lrows.Next() {
		var kind string
		var rate, amt int64
		if err := lrows.Scan(&kind, &rate, &amt); err != nil {
			t.Fatal(err)
		}
		lines = append(lines, kind+":"+strconv.FormatInt(rate, 10)+":"+strconv.FormatInt(amt, 10))
	}
	wantLines := "party:0:-5900000 sales:0:5000000 cgst:900:450000 sgst:900:450000"
	if strings.Join(lines, " ") != wantLines {
		t.Errorf("lines = %q, want %q", strings.Join(lines, " "), wantLines)
	}

	var audited int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE entity = 'tally_pull' AND user_id = $1`, u.ID).Scan(&audited); err != nil || audited != 1 {
		t.Errorf("tally_pull audit rows = %d, %v; want 1", audited, err)
	}
}

func TestPullRefusesAnotherFirmsCompany(t *testing.T) {
	ctx := context.Background()
	pool, u, c := setup(t)
	u.FirmID++ // a user of some other firm
	s := tally.NewService(pool, tally.NewClient(replay(t)))
	_, err := s.Pull(ctx, u, c.ID, time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 4, 30, 0, 0, 0, 0, time.UTC))
	if !errors.Is(err, companies.ErrNotFound) {
		t.Errorf("err = %v, want companies.ErrNotFound", err)
	}
}

func TestPullRejectsReversedDates(t *testing.T) {
	pool, u, c := setup(t)
	s := tally.NewService(pool, tally.NewClient(replay(t)))
	_, err := s.Pull(context.Background(), u, c.ID, time.Date(2026, 4, 30, 0, 0, 0, 0, time.UTC), time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC))
	if err == nil {
		t.Error("want error when from is after to")
	}
}
