package tds

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/books"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/companies"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/compliance"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/documents"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/audit"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/dbgen"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/money"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tally"
)

var (
	ErrBadRequest = errors.New("tds: invalid request")
	ErrNoBooks    = errors.New("tds: the financial year has not been synced from Tally; sync it on the Books tab first")
	ErrNotReady   = errors.New("tds: the statement is missing details")
)

var quarterRe = regexp.MustCompile(`^Q[1-4]$`)

type Service struct {
	pool   *pgxpool.Pool
	fvuDir string
	docs   *documents.Service
}

func NewService(pool *pgxpool.Pool, fvuDir string) *Service {
	return &Service{pool: pool, fvuDir: fvuDir}
}

// LedgerSection is a TDS ledger and its section code ("" when not chosen).
type LedgerSection struct {
	GUID    string `json:"guid"`
	Name    string `json:"name"`
	Section string `json:"section"`
}

// ChallanView is a TDS payment in the books with the challan details entered for it.
type ChallanView struct {
	VoucherGUID string    `json:"voucherGuid"`
	Voucher     string    `json:"voucher"`
	Date        time.Time `json:"date"`
	Ledger      string    `json:"ledger"`
	AmountPaise int64     `json:"amountPaise"`
	BSR         string    `json:"bsr"`
	Serial      string    `json:"serial"`
	Interest    int64     `json:"interestPaise"`
	Fee         int64     `json:"feePaise"`
	Others      int64     `json:"othersPaise"`
}

// DeductorDetails are the batch header's details as the screen edits them.
type DeductorDetails struct {
	Type            string    `json:"type"`
	Address         [5]string `json:"address"`
	State           string    `json:"state"`
	Pincode         string    `json:"pincode"`
	Email           string    `json:"email"`
	Phone           string    `json:"phone"`
	RespName        string    `json:"respName"`
	RespDesignation string    `json:"respDesignation"`
	RespPAN         string    `json:"respPan"`
	RespAddress     string    `json:"respAddress"`
	RespState       string    `json:"respState"`
	RespPincode     string    `json:"respPincode"`
	RespEmail       string    `json:"respEmail"`
	RespPhone       string    `json:"respPhone"`
	Saved           bool      `json:"saved"` // false: prefilled from the company's details, not saved yet
}

// Option is a choice on the screen.
type Option struct {
	Code  string `json:"code"`
	Label string `json:"label"`
}

// Settings are everything the TDS tab edits for a financial year.
type Settings struct {
	FY       string          `json:"fy"`
	Ledgers  []LedgerSection `json:"ledgers"`
	Sections []Option        `json:"sections"`
	States   []Option        `json:"states"`
	Deductor DeductorDetails `json:"deductor"`
	Challans []ChallanView   `json:"challans"`
	FVU      bool            `json:"fvu"` // the server can run FVU
}

// Settings reads the TDS tab for a financial year.
func (s *Service) Settings(ctx context.Context, u auth.User, companyID int64, fyText string) (Settings, error) {
	q := dbgen.New(s.pool)
	if err := checkCompany(ctx, q, u, companyID); err != nil {
		return Settings{}, err
	}
	fy, err := tally.ParseFY(fyText)
	if err != nil {
		return Settings{}, fmt.Errorf("%w: the year must be such as 2026-27", ErrBadRequest)
	}
	out := Settings{FY: fy.String(), FVU: s.fvuDir != ""}
	if out.Ledgers, err = tdsLedgers(ctx, q, companyID); err != nil {
		return Settings{}, err
	}
	secs, err := q.TDSSections(ctx)
	if err != nil {
		return Settings{}, err
	}
	for _, x := range secs {
		out.Sections = append(out.Sections, Option{x.Code, x.Code + ": " + x.Nature + " (" + x.Section + ")"})
	}
	states, err := q.TDSStateCodes(ctx)
	if err != nil {
		return Settings{}, err
	}
	for _, x := range states {
		out.States = append(out.States, Option{x.Code, x.Name})
	}
	if out.Deductor, err = deductorDetails(ctx, q, u, companyID); err != nil {
		return Settings{}, err
	}
	vs, err := books.Load(ctx, q, companyID, fy.Start, fy.End().AddDate(0, 3, -1))
	if err != nil {
		return Settings{}, err
	}
	_, payments := Read(vs, nil)
	entered, err := challanDetails(ctx, q, companyID)
	if err != nil {
		return Settings{}, err
	}
	guids := voucherGUIDs(vs)
	for _, p := range payments {
		if p.Date.Before(fy.Start) {
			continue
		}
		c := entered[guids[p.VoucherID]]
		out.Challans = append(out.Challans, ChallanView{VoucherGUID: guids[p.VoucherID], Voucher: p.Voucher, Date: p.Date,
			Ledger: p.Ledger, AmountPaise: int64(p.Amount), BSR: c.BSR, Serial: c.Serial, Interest: int64(c.Interest),
			Fee: int64(c.Fee), Others: int64(c.Others)})
	}
	return out, nil
}

// tdsLedgers lists the ledgers of the TDS category with their section codes.
func tdsLedgers(ctx context.Context, q *dbgen.Queries, companyID int64) ([]LedgerSection, error) {
	cats, err := q.LedgerCategoryList(ctx, companyID)
	if err != nil {
		return nil, err
	}
	secs, err := q.TDSLedgerSections(ctx, companyID)
	if err != nil {
		return nil, err
	}
	chosen := map[string]string{}
	for _, x := range secs {
		chosen[x.LedgerGuid] = x.SectionCode
	}
	var out []LedgerSection
	for _, l := range cats {
		category := l.Chosen
		if category == "" {
			category = l.ByRule
		}
		if category == "tds" {
			out = append(out, LedgerSection{GUID: l.Guid, Name: l.Name, Section: chosen[l.Guid]})
		}
	}
	return out, nil
}

// SetLedgerSection chooses a TDS ledger's section code.
func (s *Service) SetLedgerSection(ctx context.Context, u auth.User, companyID int64, guid, section string) error {
	q := dbgen.New(s.pool)
	if err := checkCompany(ctx, q, u, companyID); err != nil {
		return err
	}
	ledgers, err := tdsLedgers(ctx, q, companyID)
	if err != nil {
		return err
	}
	var old *string
	found := false
	for _, l := range ledgers {
		if l.GUID == guid {
			found = true
			if l.Section != "" {
				old = &l.Section
			}
		}
	}
	if !found {
		return fmt.Errorf("%w: that ledger is not a TDS ledger", ErrBadRequest)
	}
	secs, err := q.TDSSections(ctx)
	if err != nil {
		return err
	}
	ok := false
	for _, x := range secs {
		ok = ok || x.Code == section
	}
	if !ok {
		return fmt.Errorf("%w: %q is not a section code", ErrBadRequest, section)
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := dbgen.New(tx).SetTDSLedgerSection(ctx, dbgen.SetTDSLedgerSectionParams{CompanyID: companyID, FirmID: u.FirmID,
			LedgerGuid: guid, SectionCode: section, ChosenBy: u.ID}); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{FirmID: u.FirmID, UserID: u.ID, Entity: "tds_ledger_section",
			EntityID: strconv.FormatInt(companyID, 10) + ":" + guid, Action: "choose", Old: old, New: section})
	})
}

// SaveDeductor saves the deductor's and responsible person's details.
func (s *Service) SaveDeductor(ctx context.Context, u auth.User, companyID int64, d DeductorDetails) error {
	q := dbgen.New(s.pool)
	if err := checkCompany(ctx, q, u, companyID); err != nil {
		return err
	}
	old, _ := deductorDetails(ctx, q, u, companyID)
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := dbgen.New(tx).UpsertTDSDeductor(ctx, dbgen.UpsertTDSDeductorParams{CompanyID: companyID, FirmID: u.FirmID,
			DeductorType: d.Type, Address1: d.Address[0], Address2: d.Address[1], Address3: d.Address[2], Address4: d.Address[3],
			Address5: d.Address[4], StateCode: d.State, Pincode: d.Pincode, Email: d.Email, Phone: d.Phone, RespName: d.RespName,
			RespDesignation: d.RespDesignation, RespPan: strings.ToUpper(d.RespPAN), RespAddress1: d.RespAddress,
			RespStateCode: d.RespState, RespPincode: d.RespPincode, RespEmail: d.RespEmail, RespPhone: d.RespPhone,
			UpdatedBy: u.ID}); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{FirmID: u.FirmID, UserID: u.ID, Entity: "tds_deductor",
			EntityID: strconv.FormatInt(companyID, 10), Action: "save", Old: old, New: d})
	})
}

// ChallanInput is what a person enters for a TDS payment.
type ChallanInput struct {
	BSR      string `json:"bsr"`
	Serial   string `json:"serial"`
	Interest int64  `json:"interestPaise"`
	Fee      int64  `json:"feePaise"`
	Others   int64  `json:"othersPaise"`
}

// SaveChallan enters a payment's challan details.
func (s *Service) SaveChallan(ctx context.Context, u auth.User, companyID int64, voucherGUID string, c ChallanInput) error {
	q := dbgen.New(s.pool)
	if err := checkCompany(ctx, q, u, companyID); err != nil {
		return err
	}
	switch {
	case !bsrRe.MatchString(c.BSR):
		return fmt.Errorf("%w: the BSR code has 7 digits", ErrBadRequest)
	case !serialRe.MatchString(c.Serial):
		return fmt.Errorf("%w: the challan serial number has up to 5 digits", ErrBadRequest)
	case c.Interest < 0 || c.Fee < 0 || c.Others < 0:
		return fmt.Errorf("%w: amounts cannot be negative", ErrBadRequest)
	case voucherGUID == "":
		return fmt.Errorf("%w: no voucher", ErrBadRequest)
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if err := dbgen.New(tx).UpsertTDSChallan(ctx, dbgen.UpsertTDSChallanParams{CompanyID: companyID, FirmID: u.FirmID,
			VoucherGuid: voucherGUID, BsrCode: c.BSR, ChallanSerial: c.Serial, InterestPaise: c.Interest, FeePaise: c.Fee,
			OthersPaise: c.Others, EnteredBy: u.ID}); err != nil {
			return err
		}
		return audit.Record(ctx, tx, audit.Entry{FirmID: u.FirmID, UserID: u.ID, Entity: "tds_challan",
			EntityID: strconv.FormatInt(companyID, 10) + ":" + voucherGUID, Action: "enter", New: c})
	})
}

// StatementView is a quarter's Form 140 as the screen shows it.
type StatementView struct {
	FY       string          `json:"fy"`
	Quarter  string          `json:"quarter"`
	Problems []string        `json:"problems"`
	Notes    []string        `json:"notes"`
	CSI      *CSIFile        `json:"csi"` // the quarter's challan file; nil: not uploaded
	HowToCSI string          `json:"howToCsi"`
	Lines    []StatementLine `json:"lines"`
	Unpaid   []StatementLine `json:"unpaid"` // deductions of the quarter not yet paid by a challan
	Ready    bool            `json:"ready"`
}

// StatementLine is a deduction (or part) in the statement.
type StatementLine struct {
	Voucher string    `json:"voucher"`
	Date    time.Time `json:"date"`
	Party   string    `json:"party"`
	PAN     string    `json:"pan"`
	Ledger  string    `json:"ledger"`
	Section string    `json:"section"`
	Amount  int64     `json:"amountPaise"`
	Tax     int64     `json:"taxPaise"`
	Challan string    `json:"challan"`
}

// Statement prepares a quarter's Form 140.
func (s *Service) Statement(ctx context.Context, u auth.User, companyID int64, fy, quarter string) (StatementView, string, error) {
	q := dbgen.New(s.pool)
	if err := checkCompany(ctx, q, u, companyID); err != nil {
		return StatementView{}, "", err
	}
	st, unpaid, err := build(ctx, q, u, companyID, fy, quarter, time.Now())
	if err != nil {
		return StatementView{}, "", err
	}
	v := StatementView{FY: fy, Quarter: quarter, Problems: nonNil(st.Problems()), Notes: nonNil(st.Notes), HowToCSI: HowToGetCSI}
	if v.CSI, err = currentCSI(ctx, q, u, companyID, fy, quarter); err != nil {
		return StatementView{}, "", err
	}
	for _, l := range st.Lines {
		v.Lines = append(v.Lines, line(l.Deduction, l.Tax, st.Section(l.Deduction.LedgerGUID), l.Payment.Voucher))
	}
	for _, d := range unpaid {
		v.Unpaid = append(v.Unpaid, line(d, d.Tax, st.Section(d.LedgerGUID), ""))
	}
	v.Lines, v.Unpaid = nonNil(v.Lines), nonNil(v.Unpaid)
	v.Ready = len(v.Problems) == 0
	if !v.Ready {
		return v, "", nil
	}
	return v, st.Text(), nil
}

// File returns a quarter's Form 140 text, or ErrNotReady with what is missing.
func (s *Service) File(ctx context.Context, u auth.User, companyID int64, fy, quarter string) (string, error) {
	v, text, err := s.Statement(ctx, u, companyID, fy, quarter)
	if err != nil {
		return "", err
	}
	if !v.Ready {
		return "", fmt.Errorf("%w: %s", ErrNotReady, strings.Join(v.Problems, "; "))
	}
	if err := audit.Record(ctx, s.pool, audit.Entry{FirmID: u.FirmID, UserID: u.ID, Entity: "form140",
		EntityID: strconv.FormatInt(companyID, 10) + ":" + fy + ":" + quarter, Action: "download",
		New: map[string]any{"lines": len(v.Lines)}}); err != nil {
		return "", err
	}
	return text, nil
}

// UseDocuments gives the service the uploaded documents, where each quarter's challan file (.csi)
// is kept.
func (s *Service) UseDocuments(d *documents.Service) *Service {
	s.docs = d
	return s
}

// CSIFile is the quarter's uploaded challan file (.csi).
type CSIFile struct {
	FileID     int64     `json:"fileId"`
	Name       string    `json:"name"`
	UploadedBy string    `json:"uploadedBy"`
	UploadedAt time.Time `json:"uploadedAt"`
}

// CSIPeriod is the period a quarter's challan file is stored under: the quarter's first month.
func CSIPeriod(fyText, quarter string) (string, error) {
	fy, err := tally.ParseFY(fyText)
	if err != nil || !quarterRe.MatchString(quarter) {
		return "", fmt.Errorf("%w: choose a year such as 2026-27 and a quarter Q1 to Q4", ErrBadRequest)
	}
	return fy.Start.AddDate(0, 3*int(quarter[1]-'1'), 0).Format("2006-01"), nil
}

func currentCSI(ctx context.Context, q *dbgen.Queries, u auth.User, companyID int64, fy, quarter string) (*CSIFile, error) {
	period, err := CSIPeriod(fy, quarter)
	if err != nil {
		return nil, err
	}
	r, err := q.CurrentCSIFile(ctx, dbgen.CurrentCSIFileParams{CompanyID: companyID, FirmID: u.FirmID, Period: pgtype.Text{String: period, Valid: true}})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &CSIFile{FileID: r.ID, Name: r.OriginalName, UploadedBy: r.UploadedByName, UploadedAt: r.UploadedAt.Time}, nil
}

// Validate runs FVU on a quarter's Form 140 with the quarter's uploaded challan file (.csi),
// passed to FVU unchanged. Without one, FVU still checks the file, and the result says what is
// missing and how to download it.
func (s *Service) Validate(ctx context.Context, u auth.User, companyID int64, fy, quarter string) (FVUResult, error) {
	text, err := s.File(ctx, u, companyID, fy, quarter)
	if err != nil {
		return FVUResult{}, err
	}
	csi, err := currentCSI(ctx, dbgen.New(s.pool), u, companyID, fy, quarter)
	if err != nil {
		return FVUResult{}, err
	}
	csiPath := ""
	if csi != nil && s.docs != nil {
		_, rc, err := s.docs.Open(ctx, u, companyID, csi.FileID)
		if err != nil {
			return FVUResult{}, err
		}
		data, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			return FVUResult{}, err
		}
		// FVU allows a name of at most 25 characters; the file's own name (TAN and date) is kept.
		name := filepath.Base(csi.Name)
		if len(name) > 25 || !strings.HasSuffix(strings.ToLower(name), ".csi") {
			name = "challans.csi"
		}
		dir, err := os.MkdirTemp("", "ca-csi-*")
		if err != nil {
			return FVUResult{}, err
		}
		defer func() { _ = os.RemoveAll(dir) }()
		csiPath = filepath.Join(dir, name)
		if err := os.WriteFile(csiPath, data, 0o600); err != nil {
			return FVUResult{}, err
		}
	}
	res, err := RunFVU(ctx, s.fvuDir, text, csiPath)
	if err != nil {
		return FVUResult{}, err
	}
	if csi == nil {
		res.Missing = "No challan file (.csi) is uploaded for " + quarter + " " + fy + ". " + HowToGetCSI
	}
	return res, nil
}

// build assembles a quarter's statement from the books and the details entered.
func build(ctx context.Context, q *dbgen.Queries, u auth.User, companyID int64, fyText, quarter string, now time.Time) (Statement, []Deduction, error) {
	fy, err := tally.ParseFY(fyText)
	if err != nil || !quarterRe.MatchString(quarter) {
		return Statement{}, nil, fmt.Errorf("%w: choose a year such as 2026-27 and a quarter Q1 to Q4", ErrBadRequest)
	}
	if _, err := q.LatestSyncOfYear(ctx, dbgen.LatestSyncOfYearParams{CompanyID: companyID, Fy: fy.String()}); errors.Is(err, pgx.ErrNoRows) {
		return Statement{}, nil, ErrNoBooks
	} else if err != nil {
		return Statement{}, nil, err
	}
	qn := int(quarter[1] - '0')
	start := fy.Start.AddDate(0, 3*(qn-1), 0)
	end := start.AddDate(0, 3, -1)
	vs, err := books.Load(ctx, q, companyID, start, end.AddDate(0, 3, 0))
	if err != nil {
		return Statement{}, nil, err
	}
	pans, err := ledgerPANs(ctx, q, companyID)
	if err != nil {
		return Statement{}, nil, err
	}
	ds, ps := Read(vs, pans)
	// Form 140 is an Income-tax Act 2025 form: only deductions whose credit (the voucher date in
	// the books, taken as the earlier of payment or credit [ASSUMPTION]) is on or after the date
	// the new forms apply. Earlier ones go in Form 26Q, which this app does not prepare.
	set, err := compliance.Load(ctx, q, u.FirmID, "form_numbers.income_tax_2025_from")
	if err != nil {
		return Statement{}, nil, err
	}
	var notes []string
	var newFrom struct {
		Date string `json:"date"`
	}
	v := set.On("form_numbers.income_tax_2025_from", end)
	if v.Params == nil || json.Unmarshal(v.Params, &newFrom) != nil {
		return Statement{}, nil, fmt.Errorf("%w: the date the Income-tax Act 2025 forms apply from is not entered (Settings, Compliance values)", ErrBadRequest)
	}
	from, err := time.Parse(time.DateOnly, newFrom.Date)
	if err != nil {
		return Statement{}, nil, err
	}
	var inQuarter []Deduction
	old := 0
	for _, d := range ds {
		switch {
		case d.Date.After(end):
		case d.Date.Before(from):
			old++
		default:
			inQuarter = append(inQuarter, d)
		}
	}
	if old > 0 {
		notes = append(notes, fmt.Sprintf("%d deductions dated before %s are under the Income-tax Act 1961: they go in Form 26Q, which this app does not prepare.",
			old, from.Format("02-01-2006")))
	}
	alloc, unpaid := Allocate(inQuarter, ps)
	sections, err := sectionMap(ctx, q, companyID)
	if err != nil {
		return Statement{}, nil, err
	}
	entered, err := challanDetails(ctx, q, companyID)
	if err != nil {
		return Statement{}, nil, err
	}
	guids := voucherGUIDs(vs)
	var challans []Challan
	for _, p := range ps {
		c := entered[guids[p.VoucherID]]
		c.Payment = p
		challans = append(challans, c)
	}
	co, err := q.CompanyForTDS(ctx, dbgen.CompanyForTDSParams{ID: companyID, FirmID: u.FirmID})
	if err != nil {
		return Statement{}, nil, err
	}
	dd, err := deductorDetails(ctx, q, u, companyID)
	if err != nil {
		return Statement{}, nil, err
	}
	gstins, err := q.CompanyGSTINs(ctx, companyID)
	if err != nil {
		return Statement{}, nil, err
	}
	gstin := ""
	if len(gstins) > 0 {
		gstin = gstins[0]
	}
	return Statement{TaxYear: fy.Start.Year(), Quarter: quarter, Created: now,
		Deductor: Deductor{Name: strings.ToUpper(co.LegalName), PAN: co.Pan, TAN: co.Tan, Type: dd.Type, Address: dd.Address,
			State: dd.State, Pincode: dd.Pincode, Email: dd.Email, Phone: dd.Phone, RespName: dd.RespName,
			RespDesignation: dd.RespDesignation, RespPAN: dd.RespPAN, RespAddress: dd.RespAddress, RespState: dd.RespState,
			RespPincode: dd.RespPincode, RespEmail: dd.RespEmail, RespPhone: dd.RespPhone, GSTIN: gstin},
		Challans: challans, Lines: alloc, Notes: notes, Section: func(guid string) string { return sections[guid] }}, unpaid, nil
}

// deductorDetails reads the saved details, else prefills them from the company's details.
func deductorDetails(ctx context.Context, q *dbgen.Queries, u auth.User, companyID int64) (DeductorDetails, error) {
	r, err := q.GetTDSDeductor(ctx, companyID)
	if err == nil {
		return DeductorDetails{Type: r.DeductorType, Address: [5]string{r.Address1, r.Address2, r.Address3, r.Address4, r.Address5},
			State: r.StateCode, Pincode: r.Pincode, Email: r.Email, Phone: r.Phone, RespName: r.RespName,
			RespDesignation: r.RespDesignation, RespPAN: r.RespPan, RespAddress: r.RespAddress1, RespState: r.RespStateCode,
			RespPincode: r.RespPincode, RespEmail: r.RespEmail, RespPhone: r.RespPhone, Saved: true}, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return DeductorDetails{}, err
	}
	co, err := q.CompanyForTDS(ctx, dbgen.CompanyForTDSParams{ID: companyID, FirmID: u.FirmID})
	if errors.Is(err, pgx.ErrNoRows) {
		return DeductorDetails{}, companies.ErrNotFound
	}
	if err != nil {
		return DeductorDetails{}, err
	}
	d := DeductorDetails{Type: deductorType(co.EntityType), Email: co.Email, Phone: digits(co.Phone),
		Address: splitAddress(co.RegisteredAddress), Pincode: pinRe.FindString(lastPIN(co.RegisteredAddress))}
	states, err := q.TDSStateCodes(ctx)
	if err != nil {
		return DeductorDetails{}, err
	}
	for _, x := range states {
		if x.GstCode != "" && x.GstCode == co.RegisteredState {
			d.State = x.Code
		}
	}
	return d, nil
}

// deductorType is Form 140's deductor category for an entity type (Annexure 4); "" when not sure.
func deductorType(entity string) string {
	switch entity {
	case "private_limited", "public_limited", "opc":
		return "K"
	case "llp", "partnership":
		return "F"
	case "proprietorship":
		return "Q"
	}
	return ""
}

var pinInText = regexp.MustCompile(`[1-9][0-9]{5}`)

func lastPIN(s string) string {
	all := pinInText.FindAllString(s, -1)
	if len(all) == 0 {
		return ""
	}
	return all[len(all)-1]
}

// splitAddress puts an address into Form 140's five lines of 25 characters, at commas.
func splitAddress(a string) [5]string {
	var out [5]string
	i := 0
	for _, part := range strings.Split(a, ",") {
		part = strings.TrimSpace(pinInText.ReplaceAllString(part, ""))
		if part == "" {
			continue
		}
		if i < 5 && len(out[i])+len(part)+2 <= 25 && out[i] != "" {
			out[i] += ", " + part
			continue
		}
		if out[i] != "" {
			i++
		}
		if i >= 5 {
			break
		}
		if len(part) > 25 {
			part = part[:25]
		}
		out[i] = part
	}
	return out
}

func digits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func challanDetails(ctx context.Context, q *dbgen.Queries, companyID int64) (map[string]Challan, error) {
	rows, err := q.TDSChallans(ctx, companyID)
	if err != nil {
		return nil, err
	}
	out := map[string]Challan{}
	for _, r := range rows {
		out[r.VoucherGuid] = Challan{BSR: r.BsrCode, Serial: r.ChallanSerial, Interest: money.Paise(r.InterestPaise),
			Fee: money.Paise(r.FeePaise), Others: money.Paise(r.OthersPaise)}
	}
	return out, nil
}

func sectionMap(ctx context.Context, q *dbgen.Queries, companyID int64) (map[string]string, error) {
	rows, err := q.TDSLedgerSections(ctx, companyID)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, r := range rows {
		out[r.LedgerGuid] = r.SectionCode
	}
	return out, nil
}

func ledgerPANs(ctx context.Context, q *dbgen.Queries, companyID int64) (map[string]string, error) {
	rows, err := q.LedgerPANs(ctx, companyID)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, r := range rows {
		out[r.Name] = strings.ToUpper(r.Pan)
	}
	return out, nil
}

func voucherGUIDs(vs []books.Voucher) map[int64]string {
	out := map[int64]string{}
	for _, v := range vs {
		out[v.ID] = v.GUID
	}
	return out
}

func line(d Deduction, tax money.Paise, section, challan string) StatementLine {
	return StatementLine{Voucher: d.Voucher, Date: d.Date, Party: d.Party, PAN: d.PAN, Ledger: d.Ledger, Section: section,
		Amount: int64(d.Amount), Tax: int64(tax), Challan: challan}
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

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}
