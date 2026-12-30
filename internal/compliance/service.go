package compliance

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/audit"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/dbgen"
)

var (
	ErrNotFound    = errors.New("compliance: no such value")
	ErrCannotAdd   = errors.New("compliance: only a CA or a manager can propose a value")
	ErrCAOnly      = errors.New("compliance: only a CA can confirm a value")
	ErrNoValue     = errors.New("compliance: the version holds no value to confirm")
	ErrUnknownUnit = errors.New("compliance: unknown unit")
)

// ValidationError maps a field of the proposal to a message.
type ValidationError map[string]string

func (v ValidationError) Error() string {
	parts := make([]string, 0, len(v))
	for k, m := range v {
		parts = append(parts, k+": "+m)
	}
	slices.Sort(parts)
	return "compliance: " + strings.Join(parts, "; ")
}

type Service struct{ pool *pgxpool.Pool }

func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

// Item is one value on the settings page, with the version in force today and its history.
type Item struct {
	ID          string    `json:"id"`
	Group       string    `json:"group"`
	Description string    `json:"description"`
	Unit        string    `json:"unit"`
	Affects     []string  `json:"affects"`
	Current     Version   `json:"current"`
	History     []Version `json:"history"` // oldest first
}

// List is every value, with its version in force on today.
func (s *Service) List(ctx context.Context, u auth.User, today time.Time) ([]Item, error) {
	q := dbgen.New(s.pool)
	items, err := q.ComplianceItems(ctx)
	if err != nil {
		return nil, err
	}
	set, err := Load(ctx, q, u.FirmID, "")
	if err != nil {
		return nil, err
	}
	out := make([]Item, len(items))
	for i, it := range items {
		h := set.Versions(it.ID)
		if h == nil {
			h = []Version{}
		}
		out[i] = Item{ID: it.ID, Group: it.Grp, Description: it.Description, Unit: it.Unit, Affects: it.Affects,
			Current: set.On(it.ID, today), History: h}
	}
	return out, nil
}

// Proposal is a new version of a value. Amount is for every unit except due_rule (Params, the
// rule's parameters) and date (Date).
type Proposal struct {
	Item   string          `json:"item"`
	Amount *int64          `json:"amount"`
	Params json.RawMessage `json:"params"`
	Date   string          `json:"date"`
	From   string          `json:"from"` // YYYY-MM-DD; "" from the beginning
	To     string          `json:"to"`   // "" with no end
	Source string          `json:"source"`
	Note   string          `json:"note"`
}

// Impact is what a change to a value affects.
type Impact struct {
	PreparedForms []Affected `json:"preparedForms"` // marked "prepare again"
	Runs          []Affected `json:"runs"`          // marked "run again"
	Views         []string   `json:"views"`         // worked out again when next opened
}

// Affected is one prepared form or reconciliation run.
type Affected struct {
	ID        int64  `json:"id"`
	CompanyID int64  `json:"companyId"`
	Company   string `json:"company"`
	What      string `json:"what"` // the form or pair
	GSTIN     string `json:"gstin"`
	Period    string `json:"period"`
}

var viewNames = map[string]string{
	"forms":         "Forms that apply (onboarding)",
	"calendar":      "Compliance calendars",
	"liability":     "Liability ledgers (interest)",
	"payroll":       "Payroll ECR and ESIC files",
	"tds_statement": "TDS statements (Form 140)",
}

// Preview is what saving the proposal would affect; nothing is saved.
func (s *Service) Preview(ctx context.Context, u auth.User, p Proposal) (Impact, error) {
	q := dbgen.New(s.pool)
	it, err := q.ComplianceItem(ctx, p.Item)
	if errors.Is(err, pgx.ErrNoRows) {
		return Impact{}, ErrNotFound
	}
	if err != nil {
		return Impact{}, err
	}
	from, to, err := dates(p)
	if err != nil {
		return Impact{}, err
	}
	return impact(ctx, q, u.FirmID, it.Affects, from, to)
}

func impact(ctx context.Context, q *dbgen.Queries, firmID int64, affects []string, from, to *time.Time) (Impact, error) {
	out := Impact{PreparedForms: []Affected{}, Runs: []Affected{}, Views: []string{}}
	fromMonth, toMonth := "0000-00", "9999-99"
	if from != nil {
		fromMonth = from.Format("2006-01")
	}
	if to != nil {
		toMonth = to.Format("2006-01")
	}
	var forms, pairs []string
	for _, a := range affects {
		kind, name, _ := strings.Cut(a, ":")
		switch kind {
		case "prepared":
			forms = append(forms, name)
		case "run":
			pairs = append(pairs, name)
		case "view":
			out.Views = append(out.Views, viewNames[name])
		}
	}
	if len(forms) > 0 {
		rows, err := q.AffectedPreparedForms(ctx, dbgen.AffectedPreparedFormsParams{FirmID: firmID, Forms: forms, FromMonth: fromMonth, ToMonth: toMonth})
		if err != nil {
			return Impact{}, err
		}
		for _, r := range rows {
			out.PreparedForms = append(out.PreparedForms, Affected{ID: r.ID, CompanyID: r.CompanyID, Company: r.CompanyName, What: r.Form, GSTIN: r.Gstin, Period: r.Period})
		}
	}
	if len(pairs) > 0 {
		rows, err := q.AffectedRuns(ctx, dbgen.AffectedRunsParams{FirmID: firmID, Pairs: pairs, FromMonth: fromMonth, ToMonth: toMonth})
		if err != nil {
			return Impact{}, err
		}
		for _, r := range rows {
			out.Runs = append(out.Runs, Affected{ID: r.ID, CompanyID: r.CompanyID, Company: r.CompanyName, What: r.Pair, GSTIN: r.Gstin, Period: r.Period})
		}
	}
	return out, nil
}

// Propose saves a firm's own new version of a value (a CA or manager), marks what it affects for
// recalculation and records it in the audit log. The version is used at once, as needing a CA
// check until a CA confirms it.
func (s *Service) Propose(ctx context.Context, u auth.User, p Proposal) (int64, Impact, error) {
	if u.Role != auth.RoleCA && u.Role != auth.RoleManager {
		return 0, Impact{}, ErrCannotAdd
	}
	var id int64
	var imp Impact
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		it, err := q.ComplianceItem(ctx, p.Item)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		amount, params, err := validate(ctx, q, it, p)
		if err != nil {
			return err
		}
		from, to, err := dates(p)
		if err != nil {
			return err
		}
		set, err := Load(ctx, q, u.FirmID, it.ID)
		if err != nil {
			return err
		}
		var on time.Time // the zero date: only versions with no start cover it
		if from != nil {
			on = *from
		}
		before := set.On(it.ID, on)
		row, err := q.AddComplianceValue(ctx, dbgen.AddComplianceValueParams{ItemID: it.ID,
			FirmID: pgtype.Int8{Int64: u.FirmID, Valid: true}, Amount: amount, Params: params,
			EffectiveFrom: pgDate(from), EffectiveTo: pgDate(to), Source: strings.TrimSpace(p.Source),
			Note: strings.TrimSpace(p.Note), AddedBy: pgtype.Int8{Int64: u.ID, Valid: true}})
		if err != nil {
			return err
		}
		id = row.ID
		imp, err = impact(ctx, q, u.FirmID, it.Affects, from, to)
		if err != nil {
			return err
		}
		for _, a := range imp.PreparedForms {
			if err := q.MarkRecalc(ctx, dbgen.MarkRecalcParams{FirmID: u.FirmID, CompanyID: a.CompanyID, Kind: "prepared_form", RefID: a.ID, ValueID: id}); err != nil {
				return err
			}
		}
		for _, a := range imp.Runs {
			if err := q.MarkRecalc(ctx, dbgen.MarkRecalcParams{FirmID: u.FirmID, CompanyID: a.CompanyID, Kind: "recon_run", RefID: a.ID, ValueID: id}); err != nil {
				return err
			}
		}
		return audit.Record(ctx, tx, audit.Entry{FirmID: u.FirmID, UserID: u.ID, Entity: "compliance_value", EntityID: it.ID,
			Action: "propose", Old: auditView(before), New: map[string]any{"id": id, "amount": amount.Int64, "amountEntered": amount.Valid,
				"params": json.RawMessage(orNull(params)), "from": p.From, "to": p.To, "source": strings.TrimSpace(p.Source), "note": strings.TrimSpace(p.Note),
				"marked": len(imp.PreparedForms) + len(imp.Runs)}})
	})
	return id, imp, err
}

// Confirm records that a CA of the firm has checked a version, for that firm.
func (s *Service) Confirm(ctx context.Context, u auth.User, valueID int64) error {
	if u.Role != auth.RoleCA {
		return ErrCAOnly
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		v, err := q.ComplianceValueOfFirm(ctx, dbgen.ComplianceValueOfFirmParams{ID: valueID, FirmID: pgtype.Int8{Int64: u.FirmID, Valid: true}})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		set, err := Load(ctx, q, u.FirmID, v.ItemID)
		if err != nil {
			return err
		}
		for _, ver := range set.Versions(v.ItemID) {
			if ver.ID == valueID && !ver.Entered() {
				return ErrNoValue
			}
		}
		n, err := q.ConfirmComplianceValue(ctx, dbgen.ConfirmComplianceValueParams{FirmID: u.FirmID, ValueID: valueID, ConfirmedBy: u.ID})
		if err != nil || n == 0 {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{FirmID: u.FirmID, UserID: u.ID, Entity: "compliance_value", EntityID: v.ItemID,
			Action: "confirm", Old: map[string]any{"id": valueID, "status": NeedsCACheck}, New: map[string]any{"id": valueID, "status": Confirmed}})
	})
}

// RecalcReasons says why a prepared form or run ("prepared_form", "recon_run") needs working
// out again, one line per changed value; empty when it does not.
func RecalcReasons(ctx context.Context, q *dbgen.Queries, firmID int64, kind string, refID int64) ([]string, error) {
	rows, err := q.RecalcReasons(ctx, dbgen.RecalcReasonsParams{FirmID: firmID, Kind: kind, RefID: refID})
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, r := range rows {
		line := r.Description + " changed on " + r.AddedAt.Time.Format("02-01-2006")
		if r.EffectiveFrom.Valid {
			line += " (from " + r.EffectiveFrom.Time.Format("02-01-2006") + ")"
		}
		out = append(out, line)
	}
	return out, nil
}

func auditView(v Version) map[string]any {
	if !v.Entered() {
		return map[string]any{"status": NotEntered}
	}
	return map[string]any{"id": v.ID, "amount": v.Amount, "params": v.Params, "from": v.FromText, "to": v.ToText, "source": v.Source}
}

func orNull(b []byte) []byte {
	if len(b) == 0 {
		return []byte("null")
	}
	return b
}

func pgDate(t *time.Time) pgtype.Date {
	if t == nil {
		return pgtype.Date{}
	}
	return pgtype.Date{Time: *t, Valid: true}
}

func dates(p Proposal) (from, to *time.Time, err error) {
	v := ValidationError{}
	parse := func(field, s string) *time.Time {
		if s == "" {
			return nil
		}
		t, err := time.Parse(time.DateOnly, s)
		if err != nil {
			v[field] = "must be a date (YYYY-MM-DD)"
			return nil
		}
		return &t
	}
	from, to = parse("from", p.From), parse("to", p.To)
	if from != nil && to != nil && to.Before(*from) {
		v["to"] = "must not be before the start"
	}
	if len(v) > 0 {
		return nil, nil, v
	}
	return from, to, nil
}

var (
	monthDayRe = regexp.MustCompile(`^(0[1-9]|1[0-2])-(0[1-9]|[12][0-9]|3[01])$`)
	dateRe     = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}$`)
)

// validate checks a proposal's value against its item's unit, and returns it as stored.
func validate(ctx context.Context, q *dbgen.Queries, it dbgen.ComplianceItemRow, p Proposal) (pgtype.Int8, []byte, error) {
	v := ValidationError{}
	if strings.TrimSpace(p.Source) == "" {
		v["source"] = "is required: the notification number or a link"
	}
	var amount pgtype.Int8
	var params []byte
	needAmount := func(lo, hi int64) {
		switch {
		case p.Amount == nil:
			v["amount"] = "is required"
		case *p.Amount < lo || *p.Amount > hi:
			v["amount"] = fmt.Sprintf("must be from %d to %d", lo, hi)
		default:
			amount = pgtype.Int8{Int64: *p.Amount, Valid: true}
		}
	}
	switch it.Unit {
	case "paise", "count":
		needAmount(0, 1<<53)
	case "bp", "bp_per_month", "bp_per_year":
		needAmount(0, 10000)
	case "day_of_month":
		needAmount(1, 31)
	case "date":
		if t, err := time.Parse(time.DateOnly, p.Date); err != nil || !dateRe.MatchString(p.Date) {
			v["date"] = "must be a date (YYYY-MM-DD)"
		} else {
			params, _ = json.Marshal(map[string]string{"date": t.Format(time.DateOnly)})
		}
	case "due_rule":
		kind, err := q.DueRuleKind(ctx, strings.TrimPrefix(it.ID, "due."))
		if err != nil {
			return amount, nil, err
		}
		params, err = dueParams(kind, p.Params)
		if err != nil {
			v["params"] = err.Error()
		}
	default:
		return amount, nil, ErrUnknownUnit
	}
	if len(v) > 0 {
		return amount, nil, v
	}
	return amount, params, nil
}

// dueParams checks a due-date rule's parameters for its kind (see migration 00007).
func dueParams(kind string, raw json.RawMessage) ([]byte, error) {
	var p struct {
		Day      *int     `json:"day"`
		MarchDay *int     `json:"march_day"`
		Dates    []string `json:"dates"`
		Anchor   string   `json:"anchor"`
		Days     *int     `json:"days"`
		StateDay bool     `json:"state_day"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, errors.New("are not valid")
	}
	day := func(d *int, what string) error {
		if d == nil || *d < 1 || *d > 31 {
			return errors.New(what + " must be from 1 to 31")
		}
		return nil
	}
	out := map[string]any{}
	switch kind {
	case "month_after":
		if err := day(p.Day, "the day"); err != nil {
			return nil, err
		}
		out["day"] = *p.Day
		if p.MarchDay != nil {
			if err := day(p.MarchDay, "the day for March"); err != nil {
				return nil, err
			}
			out["march_day"] = *p.MarchDay
		}
	case "after_quarter":
		if p.StateDay {
			out["state_day"] = true
			break
		}
		if err := day(p.Day, "the day"); err != nil {
			return nil, err
		}
		out["day"] = *p.Day
	case "dates":
		if n := len(p.Dates); n != 1 && n != 2 && n != 4 {
			return nil, errors.New("need 1, 2 or 4 dates (MM-DD)")
		}
		for _, d := range p.Dates {
			if !monthDayRe.MatchString(d) {
				return nil, errors.New("each date must be MM-DD, such as 07-31")
			}
		}
		if p.Anchor != "start" && p.Anchor != "end" {
			return nil, errors.New(`anchor must be "start" or "end"`)
		}
		out["dates"], out["anchor"] = p.Dates, p.Anchor
	case "after_agm":
		if p.Days == nil || *p.Days < 0 || *p.Days > 366 {
			return nil, errors.New("days after the AGM must be from 0 to 366")
		}
		out["days"] = *p.Days
	default:
		return nil, errors.New("a due date of kind " + strconv.Quote(kind) + " cannot be changed here")
	}
	return json.Marshal(out)
}

// FieldErrors lets the server send each message next to its field.
func (v ValidationError) FieldErrors() map[string]string { return v }
