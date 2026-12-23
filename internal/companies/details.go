package companies

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/mail"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/audit"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/dbgen"
)

// Details are a company's details (plan 1.2). Dates are "YYYY-MM-DD"; "" means not given.
type Details struct {
	ID                 int64          `json:"id"`
	Version            int            `json:"version"`
	LegalName          string         `json:"legalName"`
	TradeName          string         `json:"tradeName"`
	PAN                string         `json:"pan"`
	CIN                string         `json:"cin"`
	IncorporationDate  string         `json:"incorporationDate"`
	TAN                string         `json:"tan"`
	RegisteredAddress  string         `json:"registeredAddress"`
	RegisteredState    string         `json:"registeredState"` // GST state code
	Email              string         `json:"email"`
	Phone              string         `json:"phone"`
	AccountingSoftware string         `json:"accountingSoftware"` // tally, other or none
	BooksUpTo          string         `json:"booksUpTo"`
	AuditorName        string         `json:"auditorName"`
	AuditorFirmRegNo   string         `json:"auditorFirmRegNo"`
	AuditorEmail       string         `json:"auditorEmail"`
	TraineeID          *int64         `json:"traineeId"`
	ManagerID          *int64         `json:"managerId"`
	GSTINs             []GSTIN        `json:"gstins"`
	Registrations      []Registration `json:"registrations"`
	Directors          []Director     `json:"directors"`
	Signatories        []Signatory    `json:"signatories"`

	// Missing lists the required details not yet given. Computed; ignored on update.
	Missing []string `json:"missing"`
}

type GSTIN struct {
	GSTIN            string `json:"gstin"`
	RegistrationType string `json:"registrationType"` // regular, composition, isd, sez, casual or other
	FilingFrequency  string `json:"filingFrequency"`  // monthly or qrmp
}

type Registration struct {
	Kind      string `json:"kind"` // pf, esic, pt, lwf, udyam, iec or dpiit
	Number    string `json:"number"`
	StateCode string `json:"stateCode"` // for pt and lwf only
}

type Director struct {
	Name        string `json:"name"`
	DIN         string `json:"din"`
	PAN         string `json:"pan"`
	Designation string `json:"designation"`
	Email       string `json:"email"`
	Mobile      string `json:"mobile"`
}

type Signatory struct {
	Name       string `json:"name"`
	Authorised bool   `json:"authorised"`
	HasDSC     bool   `json:"hasDsc"`
	DSCExpiry  string `json:"dscExpiry"`
}

// ValidationError maps a field path (as in the JSON, e.g. "directors.0.din") to a message.
type ValidationError map[string]string

func (v ValidationError) Error() string {
	keys := make([]string, 0, len(v))
	for k := range v {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = k + ": " + v[k]
	}
	return "invalid company details: " + strings.Join(parts, "; ")
}

// FieldErrors lets the HTTP layer show each message next to its field.
func (v ValidationError) FieldErrors() map[string]string { return v }

var ErrVersionConflict = errors.New("companies: the details were changed by someone else; reload and try again")

var (
	cinRe    = regexp.MustCompile(`^[LU][0-9]{5}[A-Z]{2}[0-9]{4}[A-Z]{3}[0-9]{6}$`)
	llpinRe  = regexp.MustCompile(`^[A-Z]{3}-[0-9]{4}$`)
	tanRe    = regexp.MustCompile(`^[A-Z]{4}[0-9]{5}[A-Z]$`)
	dinRe    = regexp.MustCompile(`^[0-9]{8}$`)
	mobileRe = regexp.MustCompile(`^[6-9][0-9]{9}$`)

	registrationTypes = []string{"", "regular", "composition", "isd", "sez", "casual", "other"}
	frequencies       = []string{"", "monthly", "qrmp"}
	softwares         = []string{"", "tally", "other", "none"}
	registrationKinds = []string{"pf", "esic", "pt", "lwf", "udyam", "iec", "dpiit"}
)

// CreateInFirm adds a company to the user's firm with optional GSTINs, each containing the PAN.
func (s *Service) CreateInFirm(ctx context.Context, u auth.User, legalName, pan string, gstins []string) (Company, error) {
	return s.create(ctx, u.FirmID, u.ID, legalName, pan, gstins)
}

// GetDetails returns one of the user's firm's companies in full, with what is still missing.
func (s *Service) GetDetails(ctx context.Context, u auth.User, id int64) (Details, error) {
	return getDetails(ctx, dbgen.New(s.pool), u.FirmID, id)
}

func getDetails(ctx context.Context, q *dbgen.Queries, firmID, id int64) (Details, error) {
	c, err := q.GetCompanyDetails(ctx, dbgen.GetCompanyDetailsParams{ID: id, FirmID: firmID})
	if errors.Is(err, pgx.ErrNoRows) {
		return Details{}, ErrNotFound
	}
	if err != nil {
		return Details{}, err
	}
	d := Details{
		ID: c.ID, Version: int(c.Version), LegalName: c.LegalName, TradeName: c.TradeName, PAN: c.Pan, CIN: c.Cin,
		IncorporationDate: fromDate(c.IncorporationDate), TAN: c.Tan, RegisteredAddress: c.RegisteredAddress,
		RegisteredState: c.RegisteredState.String, Email: c.Email, Phone: c.Phone,
		AccountingSoftware: c.AccountingSoftware, BooksUpTo: fromDate(c.BooksUpTo), AuditorName: c.AuditorName,
		AuditorFirmRegNo: c.AuditorFirmRegNo, AuditorEmail: c.AuditorEmail,
		TraineeID: fromInt(c.TraineeID), ManagerID: fromInt(c.ManagerID),
		GSTINs: []GSTIN{}, Registrations: []Registration{}, Directors: []Director{}, Signatories: []Signatory{},
	}
	gs, err := q.ListCompanyGSTINs(ctx, id)
	if err != nil {
		return Details{}, err
	}
	for _, g := range gs {
		d.GSTINs = append(d.GSTINs, GSTIN{GSTIN: g.Gstin, RegistrationType: g.RegistrationType, FilingFrequency: g.FilingFrequency})
	}
	rs, err := q.ListCompanyRegistrations(ctx, id)
	if err != nil {
		return Details{}, err
	}
	for _, r := range rs {
		d.Registrations = append(d.Registrations, Registration{Kind: r.Kind, Number: r.Number, StateCode: r.StateCode})
	}
	ds, err := q.ListCompanyDirectors(ctx, id)
	if err != nil {
		return Details{}, err
	}
	for _, x := range ds {
		d.Directors = append(d.Directors, Director{Name: x.Name, DIN: x.Din, PAN: x.Pan, Designation: x.Designation, Email: x.Email, Mobile: x.Mobile})
	}
	ss, err := q.ListCompanySignatories(ctx, id)
	if err != nil {
		return Details{}, err
	}
	for _, x := range ss {
		d.Signatories = append(d.Signatories, Signatory{Name: x.Name, Authorised: x.Authorised, HasDSC: x.HasDsc, DSCExpiry: fromDate(x.DscExpiry)})
	}
	a, err := loadAnswers(ctx, q, id)
	if err != nil {
		return Details{}, err
	}
	d.Missing = missing(d, a)
	return d, nil
}

// answers are the onboarding answers (3b) that decide which details are required. Read
// directly from company_answers: the onboarding package depends on this one, not the reverse.
type answers struct {
	entityType        string // "" when unanswered
	deductsOrCollects bool   // any TDS payment type, or collects TCS
	gstRegistered     bool
	pfRegistered      bool
	esicRegistered    bool
	ptLWFStates       []string
	hasEmployees      bool
}

func loadAnswers(ctx context.Context, q *dbgen.Queries, companyID int64) (answers, error) {
	rows, err := q.ListCompanyAnswers(ctx, companyID)
	if err != nil {
		return answers{}, err
	}
	raw := map[string][]byte{}
	for _, r := range rows {
		raw[r.QuestionKey] = r.Value
	}
	var a answers
	var payments []string
	var collects bool
	var employees int64
	for key, dst := range map[string]any{
		"entity_type": &a.entityType, "payment_types": &payments, "collects_tcs": &collects,
		"gst_registered": &a.gstRegistered, "pf_registered": &a.pfRegistered, "esic_registered": &a.esicRegistered,
		"pt_lwf_states": &a.ptLWFStates, "employees_total": &employees,
	} {
		if v, ok := raw[key]; ok {
			if err := json.Unmarshal(v, dst); err != nil {
				return answers{}, fmt.Errorf("answer %s: %w", key, err)
			}
		}
	}
	a.deductsOrCollects = len(payments) > 0 || collects
	a.hasEmployees = employees > 0
	return a, nil
}

// Update saves new details. d.Version must be the version the user started from. GSTINs can be
// added and their type and frequency changed, but not removed; the PAN cannot change.
func (s *Service) Update(ctx context.Context, u auth.User, d Details) (Details, error) {
	var out Details
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		old, err := getDetails(ctx, q, u.FirmID, d.ID)
		if err != nil {
			return err
		}
		// Check the version before the fields: a stale edit must not be judged against newer data.
		// The UPDATE below checks it again, for an edit saved in between.
		if d.Version != old.Version {
			return ErrVersionConflict
		}
		d = normalise(d)
		states, err := q.StateCodesByName(ctx)
		if err != nil {
			return err
		}
		userIDs, err := q.FirmUserIDs(ctx, u.FirmID)
		if err != nil {
			return err
		}
		if verr := validate(d, old, states, userIDs); len(verr) > 0 {
			return verr
		}

		version, err := q.UpdateCompanyDetails(ctx, dbgen.UpdateCompanyDetailsParams{
			ID: d.ID, FirmID: u.FirmID, ExpectedVersion: int32(d.Version),
			LegalName: d.LegalName, TradeName: d.TradeName, Cin: d.CIN, IncorporationDate: toDate(d.IncorporationDate),
			Tan: d.TAN, RegisteredAddress: d.RegisteredAddress, RegisteredState: toText(d.RegisteredState),
			Email: d.Email, Phone: d.Phone, AccountingSoftware: d.AccountingSoftware, BooksUpTo: toDate(d.BooksUpTo),
			AuditorName: d.AuditorName, AuditorFirmRegNo: d.AuditorFirmRegNo, AuditorEmail: d.AuditorEmail,
			TraineeID: toInt(d.TraineeID), ManagerID: toInt(d.ManagerID),
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrVersionConflict
		}
		if err != nil {
			return err
		}

		for _, g := range d.GSTINs {
			if slices.ContainsFunc(old.GSTINs, func(o GSTIN) bool { return o.GSTIN == g.GSTIN }) {
				err = q.UpdateCompanyGSTIN(ctx, dbgen.UpdateCompanyGSTINParams{CompanyID: d.ID, Gstin: g.GSTIN,
					RegistrationType: g.RegistrationType, FilingFrequency: g.FilingFrequency})
			} else {
				err = q.AddCompanyGSTINDetails(ctx, dbgen.AddCompanyGSTINDetailsParams{FirmID: u.FirmID, CompanyID: d.ID,
					Gstin: g.GSTIN, RegistrationType: g.RegistrationType, FilingFrequency: g.FilingFrequency})
			}
			if err != nil {
				return err
			}
		}
		if err := replaceLists(ctx, q, u.FirmID, d); err != nil {
			return err
		}

		out, err = getDetails(ctx, q, u.FirmID, d.ID)
		if err != nil {
			return err
		}
		if out.Version != int(version) {
			return fmt.Errorf("companies: version %d after update, want %d", out.Version, version)
		}
		stillMissing := out.Missing
		old.Missing, out.Missing = nil, nil
		if err := audit.Record(ctx, tx, audit.Entry{FirmID: u.FirmID, UserID: u.ID, Entity: "company",
			EntityID: strconv.FormatInt(d.ID, 10), Action: "update", Old: old, New: out}); err != nil {
			return err
		}
		out.Missing = stillMissing
		return nil
	})
	if err != nil {
		var verr ValidationError
		if errors.As(err, &verr) || errors.Is(err, ErrNotFound) || errors.Is(err, ErrVersionConflict) {
			return Details{}, err
		}
		return Details{}, fmt.Errorf("update company: %w", err)
	}
	return out, nil
}

func replaceLists(ctx context.Context, q *dbgen.Queries, firmID int64, d Details) error {
	if err := q.DeleteCompanyRegistrations(ctx, d.ID); err != nil {
		return err
	}
	for _, r := range d.Registrations {
		if err := q.AddCompanyRegistration(ctx, dbgen.AddCompanyRegistrationParams{FirmID: firmID, CompanyID: d.ID,
			Kind: r.Kind, Number: r.Number, StateCode: toText(r.StateCode)}); err != nil {
			return err
		}
	}
	if err := q.DeleteCompanyDirectors(ctx, d.ID); err != nil {
		return err
	}
	for i, x := range d.Directors {
		if err := q.AddCompanyDirector(ctx, dbgen.AddCompanyDirectorParams{FirmID: firmID, CompanyID: d.ID, Position: int32(i),
			Name: x.Name, Din: x.DIN, Pan: x.PAN, Designation: x.Designation, Email: x.Email, Mobile: x.Mobile}); err != nil {
			return err
		}
	}
	if err := q.DeleteCompanySignatories(ctx, d.ID); err != nil {
		return err
	}
	for i, x := range d.Signatories {
		if err := q.AddCompanySignatory(ctx, dbgen.AddCompanySignatoryParams{FirmID: firmID, CompanyID: d.ID, Position: int32(i),
			Name: x.Name, Authorised: x.Authorised, HasDsc: x.HasDSC, DscExpiry: toDate(x.DSCExpiry)}); err != nil {
			return err
		}
	}
	return nil
}

func normalise(d Details) Details {
	t, up := strings.TrimSpace, func(s string) string { return strings.ToUpper(strings.TrimSpace(s)) }
	d.LegalName, d.TradeName, d.PAN, d.CIN, d.TAN = t(d.LegalName), t(d.TradeName), up(d.PAN), up(d.CIN), up(d.TAN)
	d.IncorporationDate, d.BooksUpTo = t(d.IncorporationDate), t(d.BooksUpTo)
	d.RegisteredAddress, d.RegisteredState, d.Email, d.Phone = t(d.RegisteredAddress), t(d.RegisteredState), t(d.Email), t(d.Phone)
	d.AuditorName, d.AuditorFirmRegNo, d.AuditorEmail = t(d.AuditorName), t(d.AuditorFirmRegNo), t(d.AuditorEmail)
	d.GSTINs = slices.Clone(d.GSTINs)
	for i := range d.GSTINs {
		d.GSTINs[i].GSTIN = up(d.GSTINs[i].GSTIN)
	}
	d.Registrations = slices.Clone(d.Registrations)
	for i := range d.Registrations {
		d.Registrations[i].Number = t(d.Registrations[i].Number)
		d.Registrations[i].StateCode = t(d.Registrations[i].StateCode)
	}
	d.Directors = slices.Clone(d.Directors)
	for i, x := range d.Directors {
		d.Directors[i] = Director{Name: t(x.Name), DIN: t(x.DIN), PAN: up(x.PAN), Designation: t(x.Designation), Email: t(x.Email), Mobile: t(x.Mobile)}
	}
	d.Signatories = slices.Clone(d.Signatories)
	for i := range d.Signatories {
		d.Signatories[i].Name = t(d.Signatories[i].Name)
		d.Signatories[i].DSCExpiry = t(d.Signatories[i].DSCExpiry)
	}
	return d
}

func validate(d, old Details, states []dbgen.StateCodesByNameRow, userIDs []int64) ValidationError {
	v := ValidationError{}
	set := func(field, msg string, bad bool) {
		if bad {
			v[field] = msg
		}
	}
	isDate := func(s string) bool { _, err := time.Parse(time.DateOnly, s); return s == "" || err == nil }
	isEmail := func(s string) bool { _, err := mail.ParseAddress(s); return s == "" || err == nil }
	stateOK := func(code string) bool {
		return slices.ContainsFunc(states, func(s dbgen.StateCodesByNameRow) bool { return s.Code == code })
	}
	userOK := func(id *int64) bool { return id == nil || slices.Contains(userIDs, *id) }

	set("legalName", "is required", d.LegalName == "")
	set("pan", "cannot be changed", d.PAN != old.PAN)
	set("cin", "must be a CIN (21 characters) or an LLPIN (AAA-9999)", d.CIN != "" && !cinRe.MatchString(d.CIN) && !llpinRe.MatchString(d.CIN))
	set("incorporationDate", "must be a date", !isDate(d.IncorporationDate))
	set("tan", "must look like AAAA99999A", d.TAN != "" && !tanRe.MatchString(d.TAN))
	set("registeredState", "is not a known state", d.RegisteredState != "" && !stateOK(d.RegisteredState))
	set("email", "is not an email address", !isEmail(d.Email))
	set("accountingSoftware", "must be tally, other or none", !slices.Contains(softwares, d.AccountingSoftware))
	set("booksUpTo", "must be a date", !isDate(d.BooksUpTo))
	set("auditorEmail", "is not an email address", !isEmail(d.AuditorEmail))
	set("traineeId", "is not a user of this firm", !userOK(d.TraineeID))
	set("managerId", "is not a user of this firm", !userOK(d.ManagerID))

	for _, o := range old.GSTINs {
		if !slices.ContainsFunc(d.GSTINs, func(g GSTIN) bool { return g.GSTIN == o.GSTIN }) {
			v["gstins"] = "GSTIN " + o.GSTIN + " cannot be removed"
		}
	}
	for i, g := range d.GSTINs {
		p := "gstins." + strconv.Itoa(i) + "."
		switch {
		case !gstinRe.MatchString(g.GSTIN):
			v[p+"gstin"] = "must look like 99AAAAA9999A9Z9"
		case g.GSTIN[2:12] != d.PAN:
			v[p+"gstin"] = "does not contain the company's PAN"
		case slices.IndexFunc(d.GSTINs, func(x GSTIN) bool { return x.GSTIN == g.GSTIN }) != i:
			v[p+"gstin"] = "is listed twice"
		}
		set(p+"registrationType", "is not a known registration type", !slices.Contains(registrationTypes, g.RegistrationType))
		set(p+"filingFrequency", "must be monthly or qrmp", !slices.Contains(frequencies, g.FilingFrequency))
	}
	for i, r := range d.Registrations {
		p := "registrations." + strconv.Itoa(i) + "."
		perState := r.Kind == "pt" || r.Kind == "lwf"
		set(p+"kind", "is not a known registration", !slices.Contains(registrationKinds, r.Kind))
		set(p+"number", "is required", r.Number == "")
		switch {
		case perState && r.StateCode == "":
			v[p+"stateCode"] = "is required for PT and LWF"
		case !perState && r.StateCode != "":
			v[p+"stateCode"] = "is only for PT and LWF"
		case perState && !stateOK(r.StateCode):
			v[p+"stateCode"] = "is not a known state"
		}
	}
	for i, x := range d.Directors {
		p := "directors." + strconv.Itoa(i) + "."
		set(p+"name", "is required", x.Name == "")
		set(p+"din", "must be 8 digits", x.DIN != "" && !dinRe.MatchString(x.DIN))
		set(p+"pan", "must look like AAAAA9999A", x.PAN != "" && !panRe.MatchString(x.PAN))
		set(p+"email", "is not an email address", !isEmail(x.Email))
		set(p+"mobile", "must be a 10-digit Indian mobile number", x.Mobile != "" && !mobileRe.MatchString(x.Mobile))
	}
	for i, x := range d.Signatories {
		p := "signatories." + strconv.Itoa(i) + "."
		set(p+"name", "is required", x.Name == "")
		set(p+"dscExpiry", "must be a date", !isDate(x.DSCExpiry))
		if x.DSCExpiry != "" && !x.HasDSC {
			v[p+"dscExpiry"] = "is only for a DSC holder"
		}
	}
	return v
}

// missing lists the required details of plan 1.2 that are not yet given. Some depend on the
// onboarding answers: a CIN for a company (an LLPIN for an LLP, neither for a partnership or
// proprietorship; required while the entity type is unanswered), TAN if it deducts or collects
// tax at source, GSTINs if GST-registered, PF/ESIC codes if registered, PT or LWF per state.
func missing(d Details, a answers) []string {
	var m []string
	add := func(label string, absent bool) {
		if absent {
			m = append(m, label)
		}
	}
	add("Trade name", d.TradeName == "")
	switch a.entityType {
	case "llp":
		add("LLPIN", d.CIN == "")
	case "partnership", "proprietorship":
	default:
		add("CIN", d.CIN == "")
	}
	add("Date of incorporation", d.IncorporationDate == "")
	add("Registered office address", d.RegisteredAddress == "")
	add("Registered office state", d.RegisteredState == "")
	add("Email", d.Email == "")
	add("Phone", d.Phone == "")
	add("At least one director", len(d.Directors) == 0)
	for i, x := range d.Directors {
		n := "Director " + strconv.Itoa(i+1) + ": "
		add(n+"DIN", x.DIN == "")
		add(n+"PAN", x.PAN == "")
		add(n+"designation", x.Designation == "")
		add(n+"email", x.Email == "")
		add(n+"mobile", x.Mobile == "")
	}
	add("An authorised signatory", !slices.ContainsFunc(d.Signatories, func(s Signatory) bool { return s.Authorised }))
	add("A DSC holder with expiry date", !slices.ContainsFunc(d.Signatories, func(s Signatory) bool { return s.HasDSC && s.DSCExpiry != "" }))
	add("Statutory auditor", d.AuditorName == "" || d.AuditorFirmRegNo == "" || d.AuditorEmail == "")
	add("Accounting software", d.AccountingSoftware == "")
	add("Books maintained up to", d.BooksUpTo == "" && d.AccountingSoftware != "none")
	add("Assigned trainee", d.TraineeID == nil)
	add("Assigned manager", d.ManagerID == nil)

	add("TAN (the company deducts or collects tax at source)", a.deductsOrCollects && d.TAN == "")
	add("At least one GSTIN (the company is registered for GST)", a.gstRegistered && len(d.GSTINs) == 0)
	for _, g := range d.GSTINs {
		add("GSTIN "+g.GSTIN+": registration type", g.RegistrationType == "")
		add("GSTIN "+g.GSTIN+": filing frequency", g.FilingFrequency == "")
	}
	has := func(kind, state string) bool {
		return slices.ContainsFunc(d.Registrations, func(r Registration) bool {
			return (r.Kind == kind || (kind == "pt_or_lwf" && (r.Kind == "pt" || r.Kind == "lwf"))) && r.StateCode == state
		})
	}
	add("PF code", a.pfRegistered && !has("pf", ""))
	add("ESIC code", a.esicRegistered && !has("esic", ""))
	if a.hasEmployees {
		for _, st := range a.ptLWFStates {
			add("PT or LWF registration for state "+st, !has("pt_or_lwf", st))
		}
	}
	if m == nil {
		m = []string{}
	}
	return m
}

func fromDate(d pgtype.Date) string {
	if !d.Valid {
		return ""
	}
	return d.Time.Format(time.DateOnly)
}

func toDate(s string) pgtype.Date {
	t, err := time.Parse(time.DateOnly, s)
	return pgtype.Date{Time: t, Valid: err == nil}
}

func toText(s string) pgtype.Text { return pgtype.Text{String: s, Valid: s != ""} }

func fromInt(v pgtype.Int8) *int64 {
	if !v.Valid {
		return nil
	}
	return &v.Int64
}

func toInt(p *int64) pgtype.Int8 {
	if p == nil {
		return pgtype.Int8{}
	}
	return pgtype.Int8{Int64: *p, Valid: true}
}

// State is a GST state code and name.
type State struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

// States lists the GST states by name.
func (s *Service) States(ctx context.Context) ([]State, error) {
	rows, err := dbgen.New(s.pool).ListGSTStates(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]State, len(rows))
	for i, r := range rows {
		out[i] = State{Code: r.Code, Name: r.Name}
	}
	return out, nil
}
