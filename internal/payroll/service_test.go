package payroll_test

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/companies"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/documents"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/payroll"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/database/dbtest"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/portal"
)

// Invented firm, company and employees.
func TestRegisterUploadGivesTheMonthsReturns(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.New(t)
	u, err := auth.NewService(pool, time.Hour).CreateUser(ctx, "Test Firm", "trainee@example.test", "Test Trainee",
		auth.RoleTrainee, "a long test password")
	if err != nil {
		t.Fatal(err)
	}
	co, err := companies.NewService(pool).Create(ctx, "Test Firm", "Shree Test Traders Pvt Ltd", "AAACS1234Q", "27AAACS1234Q1Z5")
	if err != nil {
		t.Fatal(err)
	}
	store, err := documents.NewLocalStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	docs := documents.NewService(pool, store)
	docs.ReadWith(portal.NewService(pool))
	s := payroll.NewService(pool)

	if _, err := s.Get(ctx, u, co.ID, "2026-04"); !errors.Is(err, payroll.ErrNoRegister) {
		t.Errorf("before the upload: err = %v", err)
	}
	if _, err := docs.Upload(ctx, u, co.ID, "SALARY_REGISTER", "2026-04", "salaries.csv", []byte("code,name\nE1,A\n")); err == nil ||
		!strings.Contains(err.Error(), "template") {
		t.Errorf("another CSV: err = %v", err)
	}
	data, err := os.ReadFile("testdata/salary-register-202604.csv")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := docs.Upload(ctx, u, co.ID, "SALARY_REGISTER", "2026-04", "salaries.csv", data); err != nil {
		t.Fatal(err)
	}
	m, err := s.Get(ctx, u, co.ID, "2026-04")
	if err != nil {
		t.Fatal(err)
	}
	if len(m.ECR) != 3 || len(m.ESIC) != 3 || m.Totals["ecrEEShare"] != 1800+3000+1500 || m.FileName != "salaries.csv" {
		t.Errorf("month = %+v", m)
	}
	text, err := s.ECRFile(ctx, u, co.ID, "2026-04")
	if err != nil || !strings.HasPrefix(text, "100000000001#~#Asha Test#~#18000#~#") {
		t.Errorf("ECR = %q, %v", text, err)
	}
	if _, err := s.ESICFile(ctx, u, co.ID, "2026-04"); err != nil {
		t.Error(err)
	}
	if _, err := s.Get(ctx, u, co.ID, "April"); !errors.Is(err, payroll.ErrBadPeriod) {
		t.Errorf("bad month: err = %v", err)
	}
	stranger := u
	stranger.FirmID++
	if _, err := s.Get(ctx, stranger, co.ID, "2026-04"); !errors.Is(err, companies.ErrNotFound) {
		t.Errorf("other firm: err = %v", err)
	}
}
