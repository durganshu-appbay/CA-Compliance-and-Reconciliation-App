package onboarding

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/compliance"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/audit"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/dbgen"
)

// Calendar entry statuses.
const (
	StatusFiled    = "filed"
	StatusBacklog  = "backlog"  // due before the onboarding month and not recorded as filed
	StatusOverdue  = "overdue"  // due since onboarding, date passed, not recorded as filed
	StatusUpcoming = "upcoming" // due today or later
)

// CalendarEntry is one return due in the financial year.
type CalendarEntry struct {
	FormCode     string `json:"formCode"`
	Form         string `json:"form"`  // e.g. "Form 140 (old 26Q)"
	Scope        string `json:"scope"` // the GSTIN for GST forms, "" otherwise
	Period       string `json:"period"`
	PeriodStart  string `json:"periodStart"`
	DueDate      string `json:"dueDate"`
	Extended     bool   `json:"extended"` // the due date comes from a notified extension
	Status       string `json:"status"`
	AckNo        string `json:"ackNo,omitempty"`
	FiledOn      string `json:"filedOn,omitempty"`
	NeedsCACheck bool   `json:"needsCaCheck"`
}

// Undecided is a form whose due dates cannot be worked out yet, with what is awaited.
type Undecided struct {
	FormCode   string   `json:"formCode"`
	Form       string   `json:"form"`
	Scope      string   `json:"scope"`
	WaitingFor []string `json:"waitingFor"`
}

// CalendarView is the compliance calendar of one financial year.
type CalendarView struct {
	AsOf          string          `json:"asOf"`
	FinancialYear string          `json:"financialYear"`
	OnboardedOn   string          `json:"onboardedOn"`
	Entries       []CalendarEntry `json:"entries"`
	Ongoing       []string        `json:"ongoing"` // obligations with no periodic return
	Undecided     []Undecided     `json:"undecided"`
}

type dueRule struct {
	id, form, kind, gstFreq, description string
	params                               *dueParams // in force on the calendar's date
	status                               compliance.Status
	set                                  *compliance.Set
}

// Calendar lists the returns due in the financial year containing asOf for the forms that apply
// to the company (Forms). GST forms are listed per GSTIN, each by its filing frequency. Returns
// for last year that fall due this year are included. A return due before the month the company
// was onboarded, and not recorded as filed, is backlog.
func (s *Service) Calendar(ctx context.Context, u auth.User, companyID int64, asOf time.Time) (CalendarView, error) {
	forms, err := s.Forms(ctx, u, companyID, asOf)
	if err != nil {
		return CalendarView{}, err
	}
	q := dbgen.New(s.pool)
	onboarded, err := q.CompanyOnboardedOn(ctx, companyID)
	if err != nil {
		return CalendarView{}, err
	}
	gstins, err := q.ListCompanyGSTINs(ctx, companyID)
	if err != nil {
		return CalendarView{}, err
	}
	rules, err := loadDueRules(ctx, q, u.FirmID, asOf)
	if err != nil {
		return CalendarView{}, err
	}
	exts, err := q.ListDueDateExtensions(ctx)
	if err != nil {
		return CalendarView{}, err
	}
	filingRows, err := q.ListCompanyFilings(ctx, companyID)
	if err != nil {
		return CalendarView{}, err
	}
	agm, err := s.lastAGM(ctx, q, companyID)
	if err != nil {
		return CalendarView{}, err
	}

	fy := fyStart(asOf)
	from, to := date(fy, time.April, 1), date(fy+1, time.March, 31)
	backlogBefore := date(onboarded.Time.Year(), onboarded.Time.Month(), 1)
	view := CalendarView{AsOf: asOf.Format(time.DateOnly), FinancialYear: fyLabel(fy),
		OnboardedOn: onboarded.Time.Format(time.DateOnly), Entries: []CalendarEntry{}, Ongoing: []string{}, Undecided: []Undecided{}}

	for _, f := range forms.Forms {
		label := f.Number
		if f.OldNumber != "" {
			label += " (old " + f.OldNumber + ")"
		}
		if f.Status == CannotDecide {
			view.Undecided = append(view.Undecided, Undecided{FormCode: f.Code, Form: label,
				WaitingFor: prefix("Whether it applies: ", f.WaitingFor)})
			continue
		}
		undecided := func(scope string, waiting ...string) {
			view.Undecided = append(view.Undecided, Undecided{FormCode: f.Code, Form: label, Scope: scope, WaitingFor: waiting})
		}

		scopes := []dbgen.ListCompanyGSTINsRow{{}}
		if f.Authority == "gst" && f.Code != "EINVOICE" {
			if len(gstins) == 0 {
				undecided("", "Company details: the company's GSTINs")
				continue
			}
			scopes = gstins
		}
		for _, sc := range scopes {
			var matching []dueRule
			for _, r := range rules {
				if r.form == f.Code && (r.gstFreq == "" || r.gstFreq == sc.FilingFrequency) {
					matching = append(matching, r)
				}
			}
			switch {
			case len(matching) == 0 && sc.Gstin != "" && sc.FilingFrequency == "":
				undecided(sc.Gstin, "Company details: the filing frequency of GSTIN "+sc.Gstin)
				continue
			case len(matching) == 0:
				undecided(sc.Gstin, "No due-date rule for this form")
				continue
			}
			for _, r := range matching {
				switch {
				case r.params == nil:
					undecided(sc.Gstin, "Due date not yet entered: "+r.description)
					continue
				case r.kind == KindOngoing:
					view.Ongoing = appendNew(view.Ongoing, label+": "+r.description)
					continue
				}
				pers, err := periods(r.kind, *r.params, fy)
				if err != nil {
					return CalendarView{}, err
				}
				for i, per := range pers {
					// The parameters in force for this period (a change takes effect from a period).
					p, status, err := r.on(per.start)
					if err != nil {
						return CalendarView{}, err
					}
					if p == nil {
						continue
					}
					if p.NotQuarterEnd && per.start.Month()%3 == 0 {
						continue // QRMP: the quarter's last month is paid with GSTR-3B
					}
					if p.StateDay {
						code := sc.Gstin[:min(2, len(sc.Gstin))]
						day := r.set.On("qrmp."+code, per.start)
						if day.Amount == nil {
							undecided(sc.Gstin, "Compliance values: the GSTR-3B QRMP day for state code "+code)
							break
						}
						q := *p
						q.Day, p = int(*day.Amount), &q
						if day.Status != compliance.Confirmed {
							status = compliance.NeedsCACheck
						}
					}
					var agmDate *time.Time
					if r.kind == KindAfterAGM {
						// Only the AGM held after the period's year ended can be its AGM.
						if agm == nil || !agm.After(per.end) {
							if fyStart(per.start) == fy-1 {
								undecided(sc.Gstin, "Answer: Date of the last AGM (the AGM for "+per.label+")")
							}
							continue
						}
						agmDate = agm
					}
					index := i % periodsPerYear(r, len(pers))
					due, ok, err := dueDate(r.kind, *p, per, index, agmDate)
					if err != nil {
						return CalendarView{}, err
					}
					extended := false
					for _, e := range exts {
						if e.FormCode == f.Code && e.PeriodStart.Time.Equal(per.start) {
							due, extended = e.NewDueDate.Time, true
						}
					}
					if !ok || due.Before(from) || due.After(to) {
						continue
					}
					entry := CalendarEntry{FormCode: f.Code, Form: label, Scope: sc.Gstin, Period: per.label,
						PeriodStart: per.start.Format(time.DateOnly), DueDate: due.Format(time.DateOnly), Extended: extended,
						NeedsCACheck: status != compliance.Confirmed || f.NeedsCACheck}
					for _, fl := range filingRows {
						if fl.FormCode == f.Code && fl.Scope == sc.Gstin && fl.PeriodStart.Time.Equal(per.start) {
							entry.Status, entry.AckNo, entry.FiledOn = StatusFiled, fl.AckNo, fl.FiledOn.Time.Format(time.DateOnly)
						}
					}
					if entry.Status == "" {
						switch {
						case due.Before(backlogBefore):
							entry.Status = StatusBacklog
						case due.Before(asOf):
							entry.Status = StatusOverdue
						default:
							entry.Status = StatusUpcoming
						}
					}
					view.Entries = append(view.Entries, entry)
				}
			}
		}
	}
	slices.SortStableFunc(view.Entries, func(a, b CalendarEntry) int {
		return strings.Compare(a.DueDate+a.FormCode+a.Scope, b.DueDate+b.FormCode+b.Scope)
	})
	return view, nil
}

// periodsPerYear is the number of a rule's periods in one financial year.
func periodsPerYear(r dueRule, total int) int {
	if r.kind == KindDates {
		return len(r.params.Dates)
	}
	return total / 2
}

// lastAGM is the answer to "Date of the last AGM", if the question shows and is answered.
func (s *Service) lastAGM(ctx context.Context, q *dbgen.Queries, companyID int64) (*time.Time, error) {
	qs, answers, err := load(ctx, q, companyID)
	if err != nil {
		return nil, err
	}
	visible, err := qs.visibleKeys(answers)
	if err != nil {
		return nil, err
	}
	v, ok := answers["last_agm_date"].(string)
	if !ok || !visible["last_agm_date"] {
		return nil, nil
	}
	d, err := time.Parse(time.DateOnly, v)
	if err != nil {
		return nil, err
	}
	return &d, nil
}

func loadDueRules(ctx context.Context, q *dbgen.Queries, firmID int64, asOf time.Time) ([]dueRule, error) {
	rows, err := q.ListDueDateRules(ctx)
	if err != nil {
		return nil, err
	}
	set, err := compliance.Load(ctx, q, firmID, "")
	if err != nil {
		return nil, err
	}
	var out []dueRule
	for _, r := range rows {
		if !inForce(r.EffectiveFrom, r.EffectiveTo, asOf) {
			continue
		}
		rule := dueRule{id: r.ID, form: r.FormCode, kind: r.Kind, gstFreq: r.GstFrequency, description: r.Description, set: set}
		if rule.params, rule.status, err = rule.on(asOf); err != nil {
			return nil, err
		}
		out = append(out, rule)
	}
	return out, nil
}

// on is the rule's parameters in force on a date (nil when not entered), and their status.
func (r dueRule) on(d time.Time) (*dueParams, compliance.Status, error) {
	v := r.set.On("due."+r.id, d)
	p, err := parseDueParams(v.Params)
	if err != nil {
		return nil, v.Status, errors.New("due-date rule " + r.id + ": " + err.Error())
	}
	return p, v.Status, nil
}

// Filing records a form as filed for one period. Scope is the GSTIN for GST forms, "" otherwise.
type Filing struct {
	FormCode    string `json:"formCode"`
	Scope       string `json:"scope"`
	PeriodStart string `json:"periodStart"`
	AckNo       string `json:"ackNo"`
	FiledOn     string `json:"filedOn"`
}

// RecordFiling records that a form was filed (plan 1.3 H), with its acknowledgement number.
// Records are kept as evidence and audited; a period can be recorded once.
func (s *Service) RecordFiling(ctx context.Context, u auth.User, companyID int64, f Filing, today time.Time) error {
	f.AckNo, f.Scope = strings.TrimSpace(f.AckNo), strings.ToUpper(strings.TrimSpace(f.Scope))
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		if err := checkCompany(ctx, q, u, companyID); err != nil {
			return err
		}
		v := ValidationError{}
		if ok, err := q.FormExists(ctx, f.FormCode); err != nil {
			return err
		} else if !ok {
			v["formCode"] = "is not a known form"
		}
		if f.Scope != "" {
			gs, err := q.ListCompanyGSTINs(ctx, companyID)
			if err != nil {
				return err
			}
			if !slices.ContainsFunc(gs, func(g dbgen.ListCompanyGSTINsRow) bool { return g.Gstin == f.Scope }) {
				v["scope"] = "is not one of the company's GSTINs"
			}
		}
		start, err1 := time.Parse(time.DateOnly, f.PeriodStart)
		filed, err2 := time.Parse(time.DateOnly, f.FiledOn)
		if err1 != nil {
			v["periodStart"] = "must be a date"
		}
		switch {
		case err2 != nil:
			v["filedOn"] = "must be a date"
		case filed.After(today):
			v["filedOn"] = "cannot be in the future"
		}
		if f.AckNo == "" {
			v["ackNo"] = "is required"
		}
		if len(v) > 0 {
			return v
		}
		id, err := q.CreateCompanyFiling(ctx, dbgen.CreateCompanyFilingParams{FirmID: u.FirmID, CompanyID: companyID,
			FormCode: f.FormCode, Scope: f.Scope, PeriodStart: pgtype.Date{Time: start, Valid: true}, AckNo: f.AckNo,
			FiledOn: pgtype.Date{Time: filed, Valid: true}, RecordedBy: u.ID})
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" { // unique violation
			return ValidationError{"periodStart": "this period is already recorded as filed"}
		}
		if err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{FirmID: u.FirmID, UserID: u.ID, Entity: "company_filing",
			EntityID: strconv.FormatInt(id, 10), Action: "record", New: f})
	})
}

func prefix(p string, items []string) []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = p + it
	}
	return out
}
