package companies_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/companies"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/onboarding"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/database/dbtest"
)

type fixture struct {
	pool               *pgxpool.Pool
	s                  *companies.Service
	ca, trainee, other auth.User // other is in a different firm
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	ctx := context.Background()
	pool := dbtest.New(t)
	a := auth.NewService(pool, time.Hour)
	mk := func(firm, email string, role auth.Role) auth.User {
		u, err := a.CreateUser(ctx, firm, email, "User "+email, role, "a long test password")
		if err != nil {
			t.Fatal(err)
		}
		return u
	}
	return fixture{
		pool:    pool,
		s:       companies.NewService(pool),
		ca:      mk("Test Firm", "ca@example.test", auth.RoleCA),
		trainee: mk("Test Firm", "trainee@example.test", auth.RoleTrainee),
		other:   mk("Other Firm", "other@example.test", auth.RoleCA),
	}
}

// complete returns details with every required field of plan 1.2 filled. All invented.
func complete(d companies.Details, trainee, manager int64) companies.Details {
	d.TradeName = "Shree Test"
	d.CIN = "U72200MH2019PTC123456"
	d.IncorporationDate = "2019-06-14"
	d.TAN = "MUMS12345B"
	d.RegisteredAddress = "1 Test Lane, Pune"
	d.RegisteredState = "27"
	d.Email = "accounts@shreetest.example"
	d.Phone = "02012345678"
	d.AccountingSoftware = "tally"
	d.BooksUpTo = "2026-11-30"
	d.AuditorName = "Test & Associates"
	d.AuditorFirmRegNo = "123456W"
	d.AuditorEmail = "audit@testassociates.example"
	d.TraineeID, d.ManagerID = &trainee, &manager
	d.GSTINs = []companies.GSTIN{{GSTIN: "27AAACS1234Q1Z5", RegistrationType: "regular", FilingFrequency: "monthly"}}
	d.Registrations = []companies.Registration{
		{Kind: "pf", Number: "MHPUN1234567000"},
		{Kind: "pt", Number: "27123456789P", StateCode: "27"},
	}
	d.Directors = []companies.Director{{Name: "Asha Test", DIN: "01234567", PAN: "ABCPT1234K",
		Designation: "Director", Email: "asha@shreetest.example", Mobile: "9876543210"}}
	d.Signatories = []companies.Signatory{{Name: "Asha Test", Authorised: true, HasDSC: true, DSCExpiry: "2027-06-30"}}
	return d
}

func TestNewCompanyListsWhatIsMissing(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	c, err := f.s.CreateInFirm(ctx, f.trainee, "Shree Test Traders Pvt Ltd", "AAACS1234Q", nil)
	if err != nil {
		t.Fatal(err)
	}
	d, err := f.s.GetDetails(ctx, f.trainee, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Trade name", "CIN", "Date of incorporation", "Registered office address",
		"Registered office state", "Email", "Phone", "At least one director", "An authorised signatory",
		"A DSC holder with expiry date", "Statutory auditor", "Accounting software", "Books maintained up to",
		"Assigned trainee", "Assigned manager"} {
		if !slices.Contains(d.Missing, want) {
			t.Errorf("Missing = %q, want it to include %q", d.Missing, want)
		}
	}
	if len(d.GSTINs) != 0 || d.Version != 1 {
		t.Errorf("new company: GSTINs %v, version %d", d.GSTINs, d.Version)
	}
}

func TestUpdateSavesEverything(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	c, _ := f.s.CreateInFirm(ctx, f.trainee, "Shree Test Traders Pvt Ltd", "AAACS1234Q", nil)
	d, _ := f.s.GetDetails(ctx, f.trainee, c.ID)

	saved, err := f.s.Update(ctx, f.trainee, complete(d, f.trainee.ID, f.ca.ID))
	if err != nil {
		t.Fatal(err)
	}
	if len(saved.Missing) != 0 {
		t.Errorf("Missing = %q, want none", saved.Missing)
	}
	if saved.Version != 2 {
		t.Errorf("version = %d, want 2", saved.Version)
	}
	got, err := f.s.GetDetails(ctx, f.trainee, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	want := complete(d, f.trainee.ID, f.ca.ID)
	if got.CIN != want.CIN || got.IncorporationDate != want.IncorporationDate || got.RegisteredState != "27" ||
		*got.ManagerID != f.ca.ID || len(got.Registrations) != 2 || got.Registrations[1] != want.Registrations[1] ||
		got.Directors[0] != want.Directors[0] || got.Signatories[0] != want.Signatories[0] || got.GSTINs[0] != want.GSTINs[0] {
		t.Errorf("round trip:\n got %+v\nwant %+v", got, want)
	}

	// A second edit can add a GSTIN of the same PAN and change a filing frequency.
	got.GSTINs[0].FilingFrequency = "qrmp"
	got.GSTINs = append(got.GSTINs, companies.GSTIN{GSTIN: "29AAACS1234Q1Z1", RegistrationType: "regular", FilingFrequency: "monthly"})
	again, err := f.s.Update(ctx, f.trainee, got)
	if err != nil {
		t.Fatal(err)
	}
	if len(again.GSTINs) != 2 || again.GSTINs[0].FilingFrequency != "qrmp" || again.Version != 3 {
		t.Errorf("after second edit: %+v version %d", again.GSTINs, again.Version)
	}
}

func TestUpdateRefusesAStaleVersion(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	c, _ := f.s.CreateInFirm(ctx, f.trainee, "Shree Test Traders Pvt Ltd", "AAACS1234Q", nil)
	d, _ := f.s.GetDetails(ctx, f.trainee, c.ID)
	if _, err := f.s.Update(ctx, f.trainee, complete(d, f.trainee.ID, f.ca.ID)); err != nil {
		t.Fatal(err)
	}
	d.TradeName = "Someone else's edit, made on the old version"
	if _, err := f.s.Update(ctx, f.ca, d); !errors.Is(err, companies.ErrVersionConflict) {
		t.Errorf("err = %v, want ErrVersionConflict", err)
	}
}

func TestCreateRefusesAPANTheFirmAlreadyHas(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	if _, err := f.s.CreateInFirm(ctx, f.trainee, "Shree Test Traders Pvt Ltd", "AAACS1234Q", nil); err != nil {
		t.Fatal(err)
	}
	_, err := f.s.CreateInFirm(ctx, f.ca, "Shree Test Again Pvt Ltd", "aaacs1234q", nil)
	var verr companies.ValidationError
	if !errors.As(err, &verr) || verr["pan"] != "A company with this PAN already exists in your firm." {
		t.Errorf("err = %v, want a field error on pan", err)
	}
	// Another firm may have a company with the same PAN.
	if _, err := f.s.CreateInFirm(ctx, f.other, "Shree Test Traders Pvt Ltd", "AAACS1234Q", nil); err != nil {
		t.Errorf("other firm: %v", err)
	}
}

func TestCreateRefusesAGSTINListedTwice(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	_, err := f.s.CreateInFirm(ctx, f.trainee, "Shree Test Traders Pvt Ltd", "AAACS1234Q",
		[]string{"27AAACS1234Q1Z5", "29AAACS1234Q1Z1", "27aaacs1234q1z5"})
	var verr companies.ValidationError
	if !errors.As(err, &verr) || verr["gstins.2"] != "27AAACS1234Q1Z5 is listed twice" || len(verr) != 1 {
		t.Errorf("err = %v, want one field error on gstins.2", err)
	}
}

func TestUpdateChecksFields(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	c, _ := f.s.CreateInFirm(ctx, f.trainee, "Shree Test Traders Pvt Ltd", "AAACS1234Q", []string{"27AAACS1234Q1Z5"})
	base, _ := f.s.GetDetails(ctx, f.trainee, c.ID)

	cases := map[string]struct {
		edit  func(*companies.Details)
		field string
	}{
		"bad CIN":                {func(d *companies.Details) { d.CIN = "U72200MH2019" }, "cin"},
		"bad TAN":                {func(d *companies.Details) { d.TAN = "MUM12345B" }, "tan"},
		"bad incorporation date": {func(d *companies.Details) { d.IncorporationDate = "14-06-2019" }, "incorporationDate"},
		"unknown state":          {func(d *companies.Details) { d.RegisteredState = "99" }, "registeredState"},
		"bad software":           {func(d *companies.Details) { d.AccountingSoftware = "excel" }, "accountingSoftware"},
		"PT without a state":     {func(d *companies.Details) { d.Registrations = []companies.Registration{{Kind: "pt", Number: "X1"}} }, "registrations.0.stateCode"},
		"PF with a state": {func(d *companies.Details) {
			d.Registrations = []companies.Registration{{Kind: "pf", Number: "X1", StateCode: "27"}}
		}, "registrations.0.stateCode"},
		"director with bad DIN":   {func(d *companies.Details) { d.Directors = []companies.Director{{Name: "A", DIN: "123"}} }, "directors.0.din"},
		"director with bad phone": {func(d *companies.Details) { d.Directors = []companies.Director{{Name: "A", Mobile: "12345"}} }, "directors.0.mobile"},
		"DSC expiry without DSC": {func(d *companies.Details) {
			d.Signatories = []companies.Signatory{{Name: "A", DSCExpiry: "2027-01-01"}}
		}, "signatories.0.dscExpiry"},
		"trainee of another firm": {func(d *companies.Details) { id := f.other.ID; d.TraineeID = &id }, "traineeId"},
		"GSTIN removed":           {func(d *companies.Details) { d.GSTINs = nil }, "gstins"},
		"GSTIN of another PAN": {func(d *companies.Details) {
			d.GSTINs = append(d.GSTINs, companies.GSTIN{GSTIN: "27AAACT1234Q1Z5"})
		}, "gstins.1.gstin"},
		"bad filing frequency": {func(d *companies.Details) { d.GSTINs[0].FilingFrequency = "yearly" }, "gstins.0.filingFrequency"},
		"PAN changed":          {func(d *companies.Details) { d.PAN = "AAACT1234Q" }, "pan"},
	}
	for name, tc := range cases {
		d := base
		d.GSTINs = slices.Clone(base.GSTINs)
		tc.edit(&d)
		_, err := f.s.Update(ctx, f.trainee, d)
		var verr companies.ValidationError
		if !errors.As(err, &verr) {
			t.Errorf("%s: err = %v, want a ValidationError", name, err)
			continue
		}
		if _, ok := verr[tc.field]; !ok {
			t.Errorf("%s: errors %v, want one for %q", name, verr, tc.field)
		}
	}
}

func TestDetailsAreLimitedToTheFirm(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	c, _ := f.s.CreateInFirm(ctx, f.trainee, "Shree Test Traders Pvt Ltd", "AAACS1234Q", nil)
	d, _ := f.s.GetDetails(ctx, f.trainee, c.ID)
	if _, err := f.s.GetDetails(ctx, f.other, c.ID); !errors.Is(err, companies.ErrNotFound) {
		t.Errorf("GetDetails err = %v, want ErrNotFound", err)
	}
	if _, err := f.s.Update(ctx, f.other, d); !errors.Is(err, companies.ErrNotFound) {
		t.Errorf("Update err = %v, want ErrNotFound", err)
	}
}

func TestMissingDetailsFollowTheAnswers(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	ob := onboarding.NewService(f.pool)
	c, _ := f.s.CreateInFirm(ctx, f.trainee, "Shree Test Traders Pvt Ltd", "AAACS1234Q", nil)
	missingFor := func(answers map[string]string) []string {
		t.Helper()
		changes := map[string]json.RawMessage{}
		for k, v := range answers {
			changes[k] = json.RawMessage(v)
		}
		if _, err := ob.Save(ctx, f.trainee, c.ID, changes); err != nil {
			t.Fatal(err)
		}
		d, err := f.s.GetDetails(ctx, f.trainee, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		return d.Missing
	}

	// Before the entity type is answered, CIN is required (plan 1.2).
	m := missingFor(map[string]string{})
	if !slices.Contains(m, "CIN") || slices.Contains(m, "TAN (the company deducts or collects tax at source)") {
		t.Errorf("no answers: %q", m)
	}

	m = missingFor(map[string]string{
		"entity_type": `"llp"`, "payment_types": `["salary"]`, "gst_registered": `true`,
		"pf_registered": `true`, "esic_registered": `false`, "employees_total": `12`, "pt_lwf_states": `["27", "29"]`,
	})
	for _, want := range []string{"LLPIN", "TAN (the company deducts or collects tax at source)",
		"At least one GSTIN (the company is registered for GST)", "PF code", "PT or LWF registration for state 27",
		"PT or LWF registration for state 29"} {
		if !slices.Contains(m, want) {
			t.Errorf("LLP answers: missing %q from %q", want, m)
		}
	}
	if slices.Contains(m, "CIN") || slices.Contains(m, "ESIC code") {
		t.Errorf("LLP answers: CIN and ESIC should not be required: %q", m)
	}

	m = missingFor(map[string]string{"entity_type": `"partnership"`})
	if slices.Contains(m, "CIN") || slices.Contains(m, "LLPIN") {
		t.Errorf("partnership: neither CIN nor LLPIN is required: %q", m)
	}
}
