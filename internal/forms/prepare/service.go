// Package prepare prepares a company's GST forms from its synced books and uploaded GSTR-2B,
// stores them with every field's sources, lets a person enter the fields left blank, and builds
// the portal file (plan 2.3).
package prepare

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/compliance"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/books"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/companies"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/forms"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/forms/gstr1"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/forms/gstr3b"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/audit"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/dbgen"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/money"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tally"
)

var (
	ErrBadRequest = errors.New("prepare: invalid request")
	ErrNoBooks    = errors.New("prepare: this month's financial year has not been synced from Tally; sync it on the Books tab first")
	ErrNotBlank   = errors.New("prepare: only a field that was left blank can be entered by hand")
	ErrNotDraft   = errors.New("prepare: the form has been sent for review and can no longer change")
	ErrBlanks     = errors.New("prepare: fields are still blank")
	ErrNoFile     = errors.New("prepare: PMT-06 has no portal file; deposit the amounts by challan on the portal")
)

var periodRe = regexp.MustCompile(`^[0-9]{4}-(0[1-9]|1[0-2])$`)

// Forms that can be prepared.
var Forms = []string{"GSTR1", "GSTR3B", "PMT06"}

type Service struct{ pool *pgxpool.Pool }

func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

// Summary is a prepared form in the list.
type Summary struct {
	ID         int64     `json:"id"`
	Form       string    `json:"form"`
	GSTIN      string    `json:"gstin"`
	Period     string    `json:"period"`
	Status     string    `json:"status"`
	Blanks     int       `json:"blanks"`
	PreparedBy string    `json:"preparedBy"`
	PreparedAt time.Time `json:"preparedAt"`
}

// Field is a field as the screen shows it. Paise is nil when blank.
type Field struct {
	Key       string         `json:"key"`
	Section   string         `json:"section"`
	Label     string         `json:"label"`
	Paise     *int64         `json:"paise"`
	Formula   string         `json:"formula"`
	Derived   bool           `json:"derived"`
	Sources   []forms.Source `json:"sources"`
	EnteredBy string         `json:"enteredBy,omitempty"`
}

// Detail is a prepared form with its fields.
type Detail struct {
	Summary
	Notes  []string `json:"notes"`
	Recalc []string `json:"recalc"` // values changed since it was prepared: prepare it again
	Fields []Field  `json:"fields"`
}

// Prepare prepares a form for a GSTIN and "YYYY-MM" month and stores it as the current one.
func (s *Service) Prepare(ctx context.Context, u auth.User, companyID int64, form, gstin, period string) (Detail, error) {
	q := dbgen.New(s.pool)
	if err := checkCompany(ctx, q, u, companyID); err != nil {
		return Detail{}, err
	}
	if form != "GSTR1" && form != "GSTR3B" && form != "PMT06" {
		return Detail{}, fmt.Errorf("%w: the form must be GSTR1, GSTR3B or PMT06", ErrBadRequest)
	}
	if !periodRe.MatchString(period) {
		return Detail{}, fmt.Errorf("%w: the period must be YYYY-MM", ErrBadRequest)
	}
	ok, err := q.CompanyHasGSTIN(ctx, dbgen.CompanyHasGSTINParams{CompanyID: companyID, FirmID: u.FirmID, Gstin: gstin})
	if err != nil {
		return Detail{}, err
	}
	if !ok {
		return Detail{}, fmt.Errorf("%w: %s is not one of this company's GSTINs", ErrBadRequest, gstin)
	}
	f, syncID, twoBRead, err := Build(ctx, q, u.FirmID, companyID, form, gstin, period)
	if err != nil {
		return Detail{}, err
	}

	output, err := json.Marshal(orEmpty(f.Output))
	if err != nil {
		return Detail{}, err
	}
	notes, err := json.Marshal(nonNil(f.Notes))
	if err != nil {
		return Detail{}, err
	}
	var id int64
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		row, err := q.CreatePreparedForm(ctx, dbgen.CreatePreparedFormParams{FirmID: u.FirmID, CompanyID: companyID, Form: form,
			Gstin: gstin, Period: period, SyncID: syncID, Gstr2bRead: twoBRead, Output: output, Notes: notes, PreparedBy: u.ID})
		if err != nil {
			return err
		}
		id = row.ID
		params := make([]dbgen.InsertPreparedFieldsParams, len(f.Fields))
		for i, fl := range f.Fields {
			src, err := json.Marshal(nonNil(fl.Sources))
			if err != nil {
				return err
			}
			params[i] = dbgen.InsertPreparedFieldsParams{FormID: id, Position: int32(i), Key: fl.Key, Section: fl.Section,
				Label: fl.Label, Paise: pgPaise(fl.Paise), Formula: fl.Formula, Inputs: nonNil(fl.Inputs), Sources: src}
		}
		if _, err := q.InsertPreparedFields(ctx, params); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{FirmID: u.FirmID, UserID: u.ID, Entity: "prepared_form",
			EntityID: strconv.FormatInt(id, 10), Action: "prepare", New: map[string]any{
				"companyId": companyID, "form": form, "gstin": gstin, "period": period, "syncId": syncID,
				"gstr2bRead": twoBRead.Int64, "blanks": len(gstr3b.Blanks(f.Fields))}})
	})
	if err != nil {
		return Detail{}, fmt.Errorf("prepare %s: %w", form, err)
	}
	return s.Get(ctx, u, companyID, id)
}

// Build works a form out from the books of the month's latest sync and the month's current
// GSTR-2B, without storing it. It returns the form, the sync and the GSTR-2B read it used.
// Reconciliation uses it to recalculate a prepared form (the backward check).
func Build(ctx context.Context, q *dbgen.Queries, firmID, companyID int64, form, gstin, period string) (forms.Form, int64, pgtype.Int8, error) {
	start, end, _ := books.MonthRange(period)
	syncID, err := q.LatestSyncOfYear(ctx, dbgen.LatestSyncOfYearParams{CompanyID: companyID, Fy: tally.FYOf(start).String()})
	if errors.Is(err, pgx.ErrNoRows) {
		return forms.Form{}, 0, pgtype.Int8{}, ErrNoBooks
	}
	if err != nil {
		return forms.Form{}, 0, pgtype.Int8{}, err
	}
	vs, err := books.Load(ctx, q, companyID, start, end)
	if err != nil {
		return forms.Form{}, 0, pgtype.Int8{}, err
	}

	var f forms.Form
	var twoBRead pgtype.Int8
	switch form {
	case "GSTR1":
		set, err := compliance.Load(ctx, q, firmID, "threshold.gstr1_b2cl_min")
		if err != nil {
			return forms.Form{}, 0, pgtype.Int8{}, err
		}
		f = gstr1.Prepare(gstin, period, vs, func(d time.Time) (money.Paise, bool) {
			limit, _, ok := set.Amount("threshold.gstr1_b2cl_min", d) // on the invoice date
			return money.Paise(limit), ok
		})
	default:
		twoB, readID, err := loadTwoB(ctx, q, companyID, gstin, period)
		if err != nil {
			return forms.Form{}, 0, pgtype.Int8{}, err
		}
		if readID != 0 {
			twoBRead = pgtype.Int8{Int64: readID, Valid: true}
		}
		if form == "GSTR3B" {
			f = gstr3b.Prepare(gstin, vs, twoB)
		} else {
			f = gstr3b.PreparePMT06(gstin, vs, twoB)
		}
	}

	return f, syncID, twoBRead, nil
}

// loadTwoB reads the ITC summary group totals of the month's current GSTR-2B (nil when none).
func loadTwoB(ctx context.Context, q *dbgen.Queries, companyID int64, gstin, period string) (gstr3b.TwoB, int64, error) {
	readID, err := q.CurrentGSTR2BRead(ctx, dbgen.CurrentGSTR2BReadParams{CompanyID: companyID, Gstin: gstin, Period: period})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	rows, err := q.GSTR2BSummary(ctx, readID)
	if err != nil {
		return nil, 0, err
	}
	t := gstr3b.TwoB{}
	for _, r := range rows {
		if r.Section != "" {
			continue
		}
		t[[2]string{r.Part, r.Grp}] = gstr3b.Taxes{IGST: money.Paise(r.IgstPaise), CGST: money.Paise(r.CgstPaise),
			SGST: money.Paise(r.SgstPaise), Cess: money.Paise(r.CessPaise)}
	}
	return t, readID, nil
}

// List returns the current preparation of each form, GSTIN and period.
func (s *Service) List(ctx context.Context, u auth.User, companyID int64) ([]Summary, error) {
	q := dbgen.New(s.pool)
	if err := checkCompany(ctx, q, u, companyID); err != nil {
		return nil, err
	}
	rows, err := q.PreparedFormsOfCompany(ctx, dbgen.PreparedFormsOfCompanyParams{CompanyID: companyID, FirmID: u.FirmID})
	if err != nil {
		return nil, err
	}
	out := make([]Summary, len(rows))
	for i, r := range rows {
		out[i] = Summary{ID: r.ID, Form: r.Form, GSTIN: r.Gstin, Period: r.Period, Status: r.Status, Blanks: int(r.Blanks),
			PreparedBy: r.PreparedByName, PreparedAt: r.PreparedAt.Time}
	}
	return out, nil
}

// Get returns a prepared form with its fields.
func (s *Service) Get(ctx context.Context, u auth.User, companyID, formID int64) (Detail, error) {
	q := dbgen.New(s.pool)
	row, err := q.GetPreparedForm(ctx, dbgen.GetPreparedFormParams{ID: formID, CompanyID: companyID, FirmID: u.FirmID})
	if errors.Is(err, pgx.ErrNoRows) {
		return Detail{}, companies.ErrNotFound
	}
	if err != nil {
		return Detail{}, err
	}
	d := Detail{Summary: Summary{ID: row.ID, Form: row.Form, GSTIN: row.Gstin, Period: row.Period, Status: row.Status,
		PreparedBy: row.PreparedByName, PreparedAt: row.PreparedAt.Time}}
	if err := json.Unmarshal(row.Notes, &d.Notes); err != nil {
		return Detail{}, err
	}
	if d.Recalc, err = compliance.RecalcReasons(ctx, q, u.FirmID, "prepared_form", formID); err != nil {
		return Detail{}, err
	}
	fields, err := q.PreparedFields(ctx, formID)
	if err != nil {
		return Detail{}, err
	}
	for _, f := range fields {
		fd := Field{Key: f.Key, Section: f.Section, Label: f.Label, Formula: f.Formula, Derived: len(f.Inputs) > 0, EnteredBy: f.EnteredByName}
		if f.Paise.Valid {
			v := f.Paise.Int64
			fd.Paise = &v
		} else {
			d.Blanks++
		}
		if err := json.Unmarshal(f.Sources, &fd.Sources); err != nil {
			return Detail{}, err
		}
		d.Fields = append(d.Fields, fd)
	}
	return d, nil
}

// SetField enters a value by hand in a field that was left blank (or entered by hand before),
// then works out the derived fields again. Fields worked out from the books cannot be changed.
func (s *Service) SetField(ctx context.Context, u auth.User, companyID, formID int64, key string, paise int64) (Detail, error) {
	d, err := s.Get(ctx, u, companyID, formID)
	if err != nil {
		return Detail{}, err
	}
	if d.Status != "draft" {
		return Detail{}, ErrNotDraft
	}
	var old *int64
	found := false
	for _, f := range d.Fields {
		if f.Key == key {
			found = true
			if f.Derived || (f.Paise != nil && f.EnteredBy == "") {
				return Detail{}, ErrNotBlank
			}
			old = f.Paise
		}
	}
	if !found {
		return Detail{}, fmt.Errorf("%w: the form has no field %q", ErrBadRequest, key)
	}
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		n, err := q.SetPreparedField(ctx, dbgen.SetPreparedFieldParams{FormID: formID, Key: key,
			Paise: pgtype.Int8{Int64: paise, Valid: true}, EnteredBy: pgtype.Int8{Int64: u.ID, Valid: true}})
		if err != nil {
			return err
		}
		if n != 1 {
			return companies.ErrNotFound
		}
		rows, err := q.PreparedFields(ctx, formID)
		if err != nil {
			return err
		}
		fields := make([]forms.Field, len(rows))
		for i, r := range rows {
			fields[i] = forms.Field{Key: r.Key, Inputs: r.Inputs}
			if r.Paise.Valid {
				fields[i].Paise = forms.P(money.Paise(r.Paise.Int64))
			}
		}
		for _, k := range forms.Derive(fields) {
			for _, f := range fields {
				if f.Key == k {
					if err := q.SetDerivedField(ctx, dbgen.SetDerivedFieldParams{FormID: formID, Key: k, Paise: pgPaise(f.Paise)}); err != nil {
						return err
					}
				}
			}
		}
		return audit.Record(ctx, tx, audit.Entry{FirmID: u.FirmID, UserID: u.ID, Entity: "prepared_form_field",
			EntityID: strconv.FormatInt(formID, 10) + ":" + key, Action: "enter", Old: old, New: paise})
	})
	if err != nil {
		return Detail{}, err
	}
	return s.Get(ctx, u, companyID, formID)
}

// SendForReview moves a draft to "under review" (Spec 3 reviews it).
func (s *Service) SendForReview(ctx context.Context, u auth.User, companyID, formID int64) (Detail, error) {
	if _, err := s.Get(ctx, u, companyID, formID); err != nil {
		return Detail{}, err
	}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		n, err := dbgen.New(tx).SetPreparedFormStatus(ctx, dbgen.SetPreparedFormStatusParams{ID: formID, Status: "under_review"})
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrNotDraft
		}
		return audit.Record(ctx, tx, audit.Entry{FirmID: u.FirmID, UserID: u.ID, Entity: "prepared_form",
			EntityID: strconv.FormatInt(formID, 10), Action: "send_for_review", Old: "draft", New: "under_review"})
	})
	if err != nil {
		return Detail{}, err
	}
	return s.Get(ctx, u, companyID, formID)
}

// File returns the portal JSON of a prepared form and its file name. GSTR-3B's is built from the
// fields and refused while any is blank; GSTR-1's is the JSON built at preparation (its blank
// fields are sections to complete on the portal).
func (s *Service) File(ctx context.Context, u auth.User, companyID, formID int64) ([]byte, string, error) {
	q := dbgen.New(s.pool)
	row, err := q.GetPreparedForm(ctx, dbgen.GetPreparedFormParams{ID: formID, CompanyID: companyID, FirmID: u.FirmID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, "", companies.ErrNotFound
	}
	if err != nil {
		return nil, "", err
	}
	name := fmt.Sprintf("%s-%s-%s.json", row.Form, row.Gstin, row.Period)
	switch row.Form {
	case "GSTR1":
		return row.Output, name, nil
	case "GSTR3B":
		d, err := s.Get(ctx, u, companyID, formID)
		if err != nil {
			return nil, "", err
		}
		fields := make([]forms.Field, len(d.Fields))
		for i, f := range d.Fields {
			fields[i] = forms.Field{Key: f.Key}
			if f.Paise != nil {
				fields[i].Paise = forms.P(money.Paise(*f.Paise))
			}
		}
		out, err := gstr3b.PortalJSON(row.Gstin, row.Period, fields)
		if err != nil {
			return nil, "", fmt.Errorf("%w: %d fields need a value", ErrBlanks, len(gstr3b.Blanks(fields)))
		}
		js, err := json.MarshalIndent(out, "", "  ")
		return js, name, err
	}
	return nil, "", ErrNoFile
}

func checkCompany(ctx context.Context, q *dbgen.Queries, u auth.User, companyID int64) error {
	ok, err := q.CompanyInFirm(ctx, dbgen.CompanyInFirmParams{ID: companyID, FirmID: u.FirmID})
	if err != nil {
		return err
	}
	if !ok {
		return companies.ErrNotFound
	}
	return nil
}

func pgPaise(p *money.Paise) pgtype.Int8 {
	if p == nil {
		return pgtype.Int8{}
	}
	return pgtype.Int8{Int64: int64(*p), Valid: true}
}

func orEmpty(v any) any {
	if v == nil {
		return map[string]any{}
	}
	return v
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}
