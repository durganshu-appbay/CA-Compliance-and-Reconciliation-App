package payroll

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/companies"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/compliance"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/documents"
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

type Service struct {
	pool *pgxpool.Pool
	docs *documents.Service // the uploaded ESIC template; nil: the app's own layout
}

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
	rates, notes, err := loadRates(ctx, q, u.FirmID, companyID, period)
	if err != nil {
		return Month{}, err
	}
	m := Month{Period: period, FileName: reg.OriginalName, Returns: Prepare(emps, rates), Totals: map[string]int64{}}
	m.Problems = append(notes, m.Problems...)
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
	// With an uploaded template, a copy of it is filled, once its columns are confirmed.
	v, t, data, err := s.template(ctx, u, companyID)
	if err != nil {
		return nil, err
	}
	if v.FileName != "" && v.Confirmed == nil {
		return nil, ErrMatchESIC
	}
	if err := s.audit(ctx, u, companyID, period, "esic", len(m.ESIC)); err != nil {
		return nil, err
	}
	if v.FileName != "" {
		return FillTemplate(data, t, v.Confirmed, m.ESIC)
	}
	return ESICWorkbook(m.ESIC)
}

func (s *Service) audit(ctx context.Context, u auth.User, companyID int64, period, file string, lines int) error {
	return audit.Record(ctx, s.pool, audit.Entry{FirmID: u.FirmID, UserID: u.ID, Entity: "payroll_return",
		EntityID: strconv.FormatInt(companyID, 10) + ":" + period, Action: "download_" + file, New: map[string]any{"lines": lines}})
}

// loadRates reads the rates and ceilings for a wage month ("2026-09"): rates and the ESI limit
// in force on the 1st, the wage ceiling day by day, and whether the company pays PF up to the
// ceiling. notes say what the screen should know (a rate that changes within the month).
func loadRates(ctx context.Context, q *dbgen.Queries, firmID, companyID int64, period string) (r Rates, notes []string, err error) {
	start, err := time.Parse("2006-01", period)
	if err != nil {
		return Rates{}, nil, ErrBadPeriod
	}
	end := start.AddDate(0, 1, -1)
	set, err := compliance.Load(ctx, q, firmID, "")
	if err != nil {
		return Rates{}, nil, err
	}
	for item, dst := range map[string]*int64{"rate.epf_employee_rate": &r.EPFEmployeeBP, "rate.eps_rate": &r.EPSBP,
		"rate.esi_employee_rate": &r.ESIEmployeeBP, "rate.esi_employer_rate": &r.ESIEmployerBP, "threshold.esi_wage_limit": (*int64)(&r.ESILimit)} {
		v, ver, ok := set.Amount(item, start)
		if !ok {
			return Rates{}, nil, fmt.Errorf("%w: %s", ErrNoRate, item)
		}
		*dst = v
		if len(set.Segments(item, start, end)) > 1 {
			notes = append(notes, fmt.Sprintf("%s changes within the month; the value in force on the 1st (%s) is used.", strings.TrimSuffix(ver.Source, "."), start.Format("02-01-2006")))
		}
	}
	r.MonthDays = end.Day()
	for _, g := range set.Segments("threshold.eps_wage_ceiling", start, end) {
		if g.Version.Amount == nil {
			return Rates{}, nil, fmt.Errorf("%w: the EPF wage ceiling from %s", ErrNoRate, g.From.Format("02-01-2006"))
		}
		r.Ceiling = append(r.Ceiling, CeilingPart{Days: g.Days(), Ceiling: money.Paise(*g.Version.Amount)})
	}
	if len(r.Ceiling) > 1 {
		notes = append(notes, "The EPF wage ceiling changes within the month: EPS and EDLI wages are worked out day by day (one ECR for the month).")
	}
	raw, err := q.CompanyAnswer(ctx, dbgen.CompanyAnswerParams{CompanyID: companyID, QuestionKey: "pf_wages_basis"})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		notes = append(notes, `Onboarding does not say whether PF is paid on full wages or up to the ceiling, so EPF wages are used as entered.`)
	case err != nil:
		return Rates{}, nil, err
	default:
		var basis string
		if err := json.Unmarshal(raw, &basis); err != nil {
			return Rates{}, nil, err
		}
		onCeiling := basis == "ceiling"
		r.PFOnCeiling = &onCeiling
	}
	return r, notes, nil
}
