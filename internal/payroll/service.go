package payroll

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/companies"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/audit"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/dbgen"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/money"
)

var (
	ErrBadPeriod  = errors.New("payroll: the month must be YYYY-MM")
	ErrNoRegister = errors.New("payroll: no salary register in the template is uploaded for this month; upload it on the Documents tab")
	ErrNoRate     = errors.New("payroll: a payroll rate or ceiling is not entered")
)

var monthRe = regexp.MustCompile(`^[0-9]{4}-(0[1-9]|1[0-2])$`)

type Service struct{ pool *pgxpool.Pool }

func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

// Month is a month's payroll returns, with totals for the screen. Amounts are paise.
type Month struct {
	Period   string `json:"period"`
	FileName string `json:"fileName"`
	Returns
	Totals map[string]int64 `json:"totals"` // ECR in rupees (ecr*), ESIC in paise (esic*)
}

// Get prepares a month's ECR and ESIC lines from the month's current salary register.
func (s *Service) Get(ctx context.Context, u auth.User, companyID int64, period string) (Month, error) {
	q := dbgen.New(s.pool)
	ok, err := q.CompanyInFirm(ctx, dbgen.CompanyInFirmParams{ID: companyID, FirmID: u.FirmID})
	if err != nil {
		return Month{}, err
	}
	if !ok {
		return Month{}, companies.ErrNotFound
	}
	if !monthRe.MatchString(period) {
		return Month{}, ErrBadPeriod
	}
	reg, err := q.CurrentSalaryRegister(ctx, dbgen.CurrentSalaryRegisterParams{CompanyID: companyID, Period: period})
	if errors.Is(err, pgx.ErrNoRows) {
		return Month{}, ErrNoRegister
	}
	if err != nil {
		return Month{}, err
	}
	rows, err := q.SalaryRows(ctx, reg.ID)
	if err != nil {
		return Month{}, err
	}
	emps := make([]Employee, len(rows))
	for i, r := range rows {
		emps[i] = Employee{Code: r.EmployeeCode, Name: r.Name, UAN: r.Uan, ESICIP: r.EsicIp, Gross: money.Paise(r.GrossPaise),
			EPFWages: money.Paise(r.EpfWagesPaise), DaysPaid: int(r.DaysPaid), NCPDays: int(r.NcpDays), EPSMember: r.EpsMember,
			ESICReason: r.EsicReason}
		if r.LastWorkingDay.Valid {
			t := r.LastWorkingDay.Time
			emps[i].LastWorkingDay = &t
		}
	}
	rates, err := loadRates(ctx, q)
	if err != nil {
		return Month{}, err
	}
	m := Month{Period: period, FileName: reg.OriginalName, Returns: Prepare(emps, rates), Totals: map[string]int64{}}
	for _, l := range m.ECR {
		m.Totals["ecrEEShare"] += l.EEShare
		m.Totals["ecrEPSShare"] += l.EPSShare
		m.Totals["ecrERShare"] += l.ERShare
	}
	for _, l := range m.ESIC {
		m.Totals["esicEmployee"] += int64(l.Employee)
		m.Totals["esicEmployer"] += int64(l.Employer)
	}
	if m.ECR == nil {
		m.ECR = []ECRLine{}
	}
	if m.ESIC == nil {
		m.ESIC = []ESICLine{}
	}
	return m, nil
}

// ECRFile is the month's ECR text; the download is recorded in the audit log.
func (s *Service) ECRFile(ctx context.Context, u auth.User, companyID int64, period string) (string, error) {
	m, err := s.Get(ctx, u, companyID, period)
	if err != nil {
		return "", err
	}
	if err := s.audit(ctx, u, companyID, period, "ecr", len(m.ECR)); err != nil {
		return "", err
	}
	return ECRText(m.ECR), nil
}

// ESICFile is the month's ESIC workbook; the download is recorded in the audit log.
func (s *Service) ESICFile(ctx context.Context, u auth.User, companyID int64, period string) ([]byte, error) {
	m, err := s.Get(ctx, u, companyID, period)
	if err != nil {
		return nil, err
	}
	if err := s.audit(ctx, u, companyID, period, "esic", len(m.ESIC)); err != nil {
		return nil, err
	}
	return ESICWorkbook(m.ESIC)
}

func (s *Service) audit(ctx context.Context, u auth.User, companyID int64, period, file string, lines int) error {
	return audit.Record(ctx, s.pool, audit.Entry{FirmID: u.FirmID, UserID: u.ID, Entity: "payroll_return",
		EntityID: strconv.FormatInt(companyID, 10) + ":" + period, Action: "download_" + file, New: map[string]any{"lines": lines}})
}

func loadRates(ctx context.Context, q *dbgen.Queries) (Rates, error) {
	var r Rates
	for key, dst := range map[string]*int64{"epf_employee_rate": &r.EPFEmployeeBP, "eps_rate": &r.EPSBP,
		"esi_employee_rate": &r.ESIEmployeeBP, "esi_employer_rate": &r.ESIEmployerBP} {
		rows, err := q.TaxRateValues(ctx, key)
		if err != nil {
			return Rates{}, err
		}
		if len(rows) == 0 {
			return Rates{}, fmt.Errorf("%w: %s", ErrNoRate, key)
		}
		*dst = rows[len(rows)-1].Value.Int64
	}
	for key, dst := range map[string]*money.Paise{"eps_wage_ceiling": &r.EPSCeiling, "esi_wage_limit": &r.ESILimit} {
		rows, err := q.ThresholdValues(ctx, key)
		if err != nil {
			return Rates{}, err
		}
		if len(rows) == 0 {
			return Rates{}, fmt.Errorf("%w: %s", ErrNoRate, key)
		}
		*dst = money.Paise(rows[len(rows)-1].Value.Int64)
	}
	return r, nil
}
