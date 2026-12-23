package companies_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/companies"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/database/dbtest"
)

// Invented test data: no real company, PAN or GSTIN.
const (
	pan   = "AAACS1234Q"
	gstin = "27AAACS1234Q1Z5"
)

func setup(t *testing.T) (*companies.Service, int64) {
	t.Helper()
	pool := dbtest.New(t)
	u, err := auth.NewService(pool, time.Hour).CreateUser(context.Background(),
		"Test Firm", "ca@example.test", "Test CA", auth.RoleCA, "a long test password")
	if err != nil {
		t.Fatal(err)
	}
	return companies.NewService(pool), u.FirmID
}

func TestCreateListGet(t *testing.T) {
	ctx := context.Background()
	s, firmID := setup(t)

	c, err := s.Create(ctx, "Test Firm", "Shree Test Traders Pvt Ltd", pan, gstin)
	if err != nil {
		t.Fatal(err)
	}
	if c.FirmID != firmID || c.LegalName != "Shree Test Traders Pvt Ltd" || len(c.GSTINs) != 1 || c.GSTINs[0] != gstin {
		t.Errorf("created %+v", c)
	}

	list, err := s.List(ctx, firmID)
	if err != nil || len(list) != 1 || list[0].ID != c.ID || list[0].GSTINs[0] != gstin {
		t.Fatalf("List = %+v, %v", list, err)
	}

	got, err := s.Get(ctx, firmID, c.ID)
	if err != nil || got.ID != c.ID {
		t.Errorf("Get = %+v, %v", got, err)
	}
}

func TestGetIsLimitedToTheFirm(t *testing.T) {
	ctx := context.Background()
	s, firmID := setup(t)
	c, err := s.Create(ctx, "Test Firm", "Shree Test Traders Pvt Ltd", pan, gstin)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, firmID+1, c.ID); !errors.Is(err, companies.ErrNotFound) {
		t.Errorf("other firm's Get err = %v, want ErrNotFound", err)
	}
	if list, _ := s.List(ctx, firmID+1); len(list) != 0 {
		t.Errorf("other firm sees %d companies", len(list))
	}
}

func TestCreateRejects(t *testing.T) {
	ctx := context.Background()
	s, _ := setup(t)
	cases := map[string][4]string{
		"unknown firm":         {"No Such Firm", "X Pvt Ltd", pan, gstin},
		"bad pan":              {"Test Firm", "X Pvt Ltd", "AAACS1234", gstin},
		"bad gstin":            {"Test Firm", "X Pvt Ltd", pan, "27AAACS1234Q1X5"},
		"gstin of another pan": {"Test Firm", "X Pvt Ltd", pan, "27AAACT1234Q1Z5"},
		"empty legal name":     {"Test Firm", "", pan, gstin},
	}
	for name, c := range cases {
		if _, err := s.Create(ctx, c[0], c[1], c[2], c[3]); err == nil {
			t.Errorf("%s: want error", name)
		}
	}
}
