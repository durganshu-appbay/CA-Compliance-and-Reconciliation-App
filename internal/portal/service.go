// Package portal reads the files downloaded from the GST and income-tax portals when they are
// uploaded on the Documents tab (plan 2.1, the "other side"), and shows what was read:
//
//   - GSTR2B (monthly): the GSTR-2B JSON (package gstr2b)
//   - GST_FILED (monthly): the filed GSTR-1 JSON (package gstr1) or GSTR-3B PDF (package gstr3b)
//   - FORM168_AIS (yearly): Form 26AS or Form 168 as text (package form26as)
//
// A file of another type in these slots, such as an AIS or an Excel GSTR-2B, is stored but not
// read; the Portal data tab says so. A file that cannot be read, or that is for another GSTIN,
// PAN or period, is refused with a message saying why. Nothing here compares the portal with
// the books: that is reconciliation (4d, 4f).
package portal

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/companies"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/documents"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/forms/gstr1"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/payroll"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/audit"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/dbgen"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/money"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/portal/form26as"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/portal/gstr2b"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/portal/gstr3b"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/portal/itr"
)

// Kinds of portal_reads.
const (
	KindGSTR1    = "gstr1"
	KindGSTR3B   = "gstr3b"
	KindGSTR2B   = "gstr2b"
	KindForm26AS = "form26as"
	KindSalary   = "salary_register"
	KindITR      = "itr"
	KindNotRead  = "not_read"
)

// Service reads uploads (as the documents service's Reader) and lists what was read.
type Service struct{ pool *pgxpool.Pool }

func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

// refuse is how a file that cannot be used is refused: a message next to the upload.
func refuse(format string, a ...any) error {
	return documents.ValidationError{"file": fmt.Sprintf(format, a...)}
}

// Prepare reads the file of a portal document before it is stored.
func (s *Service) Prepare(ctx context.Context, u auth.User, companyID int64, f documents.File, data []byte) (documents.Reading, error) {
	base := reading{user: u, companyID: companyID, period: f.Period}
	switch {
	case f.Code == "GSTR2B" && f.Type == "application/json":
		r, err := gstr2b.Parse(data)
		if err != nil {
			return nil, refuse("This is not a GSTR-2B JSON file from the GST portal: %s.", detail(err, gstr2b.ErrNotGSTR2B))
		}
		if r.Period != f.Period {
			return nil, refuse("This GSTR-2B is for %s, not %s.", month(r.Period), month(f.Period))
		}
		return gstr2bReading{base, r}, nil
	case f.Code == "GST_FILED" && f.Type == "application/json":
		r, err := gstr1.ParseFiled(data)
		if err != nil {
			return nil, refuse("This is not a GSTR-1 JSON file from the GST portal: %s.", strings.TrimPrefix(err.Error(), "gstr1: "))
		}
		if r.Period != f.Period {
			return nil, refuse("This GSTR-1 is for %s, not %s.", month(r.Period), month(f.Period))
		}
		return gstr1Reading{base, r, data}, nil
	case f.Code == "GST_FILED" && f.Type == "application/pdf":
		r, err := gstr3b.ReadPDF(ctx, data)
		if errors.Is(err, gstr3b.ErrNotGSTR3B) {
			// Kept with blank figures, for a person to type in beside the PDF (Portal data tab).
			return gstr3bReading{base, gstr3b.Return{Period: f.Period, Values: gstr3b.Blank()}, detail(err, gstr3b.ErrNotGSTR3B)}, nil
		}
		if err != nil {
			return nil, err
		}
		if r.Period != f.Period {
			return nil, refuse("This GSTR-3B is for %s, not %s.", month(r.Period), month(f.Period))
		}
		return gstr3bReading{base, r, ""}, nil
	case f.Code == "FORM168_AIS" && f.Type == "text/plain":
		st, err := form26as.Parse(data)
		if err != nil {
			return nil, refuse("This is not a Form 26AS or Form 168 text file from TRACES: %s.", detail(err, form26as.ErrNotStatement))
		}
		if st.Year != f.Period {
			return nil, refuse("This Form %s is for %s, not %s.", st.Form, st.Year, f.Period)
		}
		return form26asReading{base, st}, nil
	case f.Code == "SALARY_REGISTER" && f.Type == "text/csv":
		emps, err := payroll.Read(data)
		if err != nil {
			return nil, refuse("This is not a salary register in the app's template: %s.", detail(err, payroll.ErrNotRegister))
		}
		return salaryReading{base, emps}, nil
	case f.Code == "ITR_FILED" && f.Type == "application/json":
		r, err := itr.Parse(data)
		if errors.Is(err, itr.ErrOtherForm) {
			return notRead{base, "Only the ITR-6 (companies) is read; this return is stored, not read yet."}, nil
		}
		if err != nil {
			return nil, refuse("This is not an ITR JSON file from the e-filing portal: %s.", detail(err, itr.ErrNotITR))
		}
		if r.FY != f.Period {
			return nil, refuse("This ITR is for the financial year %s (AY %s), not %s.", r.FY, r.AssessmentYear, f.Period)
		}
		return itrReading{base, r}, nil
	case f.Code == "ESIC_TEMPLATE":
		t, err := payroll.ReadTemplate(data)
		if err != nil {
			return nil, refuse("This is not the ESIC monthly contribution template: %s.", detail(err, payroll.ErrNotTemplate))
		}
		if !slices.Contains(t.Suggest(), "ip") {
			return nil, refuse("This is not the ESIC monthly contribution template: no column for the IP number was found.")
		}
		return nil, nil // stored as it is; a copy is filled each month
	case f.Code == "TDS_CSI":
		co, err := dbgen.New(s.pool).CompanyForTDS(ctx, dbgen.CompanyForTDSParams{ID: companyID, FirmID: u.FirmID})
		if err != nil {
			return nil, err
		}
		if msg := CSITANProblem(f.Name, data, co.Tan); msg != "" {
			return nil, refuse("%s", msg)
		}
		return nil, nil // stored as it is, for FVU
	case f.Code == "GSTR2B" || f.Code == "GST_FILED" || f.Code == "FORM168_AIS" || f.Code == "ITR_FILED" || f.Code == "ANNUAL_FILED":
		return notRead{base, whyNotRead(f)}, nil
	}
	return nil, nil
}

func whyNotRead(f documents.File) string {
	switch f.Code {
	case "GSTR2B":
		return "Only the GSTR-2B JSON file is read."
	case "GST_FILED":
		return "Only the filed GSTR-1 JSON file and the filed GSTR-3B PDF are read."
	case "ITR_FILED":
		return "Only the ITR-6 JSON file is read."
	case "ANNUAL_FILED":
		return "Other annual forms are stored but not read yet."
	default:
		return "Only the Form 26AS or Form 168 text file is read; the AIS is not read yet."
	}
}

// detail is an error's message without the reader's prefix.
func detail(err, prefix error) string {
	return strings.TrimPrefix(strings.TrimPrefix(err.Error(), prefix.Error()), ": ")
}

// month turns "2026-04" into "April 2026".
func month(p string) string {
	t, err := time.Parse("2006-01", p)
	if err != nil {
		return p
	}
	return t.Format("January 2006")
}

// reading holds what every kind of reading needs to be saved.
type reading struct {
	user      auth.User
	companyID int64
	period    string
}

// save records the read and its audit entry, and returns the read's id.
func (b reading) save(ctx context.Context, q *dbgen.Queries, tx pgx.Tx, fileID int64, kind, gstin, pan string, summary map[string]any) (int64, error) {
	js, err := json.Marshal(summary)
	if err != nil {
		return 0, err
	}
	id, err := q.CreatePortalRead(ctx, dbgen.CreatePortalReadParams{FirmID: b.user.FirmID, CompanyID: b.companyID,
		DocumentID: fileID, Kind: kind, Gstin: gstin, Pan: pan, Period: b.period, Summary: js, ReadBy: b.user.ID})
	if err != nil {
		return 0, err
	}
	// The audit entry says what was read, not the file's contents.
	err = audit.Record(ctx, tx, audit.Entry{FirmID: b.user.FirmID, UserID: b.user.ID, Entity: "portal_read",
		EntityID: strconv.FormatInt(id, 10), Action: "read", New: map[string]any{
			"documentId": fileID, "companyId": b.companyID, "kind": kind, "period": b.period, "gstin": gstin, "pan": pan,
		}})
	return id, err
}

// checkGSTIN refuses a file for a GSTIN that is not one of the company's.
func (b reading) checkGSTIN(ctx context.Context, q *dbgen.Queries, gstin string) error {
	ok, err := q.CompanyHasGSTIN(ctx, dbgen.CompanyHasGSTINParams{CompanyID: b.companyID, FirmID: b.user.FirmID, Gstin: gstin})
	if err != nil {
		return err
	}
	if !ok {
		return refuse("This file is for GSTIN %s, which is not one of this company's GSTINs.", gstin)
	}
	return nil
}

type gstr2bReading struct {
	reading
	r gstr2b.Return
}

func (g gstr2bReading) Save(ctx context.Context, tx pgx.Tx, fileID int64) error {
	q := dbgen.New(tx)
	if err := g.checkGSTIN(ctx, q, g.r.GSTIN); err != nil {
		return err
	}
	id, err := g.save(ctx, q, tx, fileID, KindGSTR2B, g.r.GSTIN, "", gstr2bSummary(g.r))
	if err != nil {
		return err
	}
	docs := make([]dbgen.InsertGSTR2BDocumentsParams, len(g.r.Docs))
	for i, d := range g.r.Docs {
		docs[i] = dbgen.InsertGSTR2BDocumentsParams{FirmID: g.user.FirmID, ReadID: id, Part: d.Part, Section: d.Section,
			SupplierGstin: d.SupplierGSTIN, SupplierName: d.SupplierName, SupplierFiled: pgDate(d.SupplierFiled),
			SupplierPeriod: d.SupplierPeriod, DocType: d.Type, SupplyType: d.SupplyType, Number: d.Number,
			DocDate: pgDate(d.Date), OriginalType: d.OriginalType, OriginalNumber: d.OriginalNumber,
			OriginalDate: pgDate(d.OriginalDate), PlaceOfSupply: d.PlaceOfSupply, ReverseCharge: d.ReverseCharge,
			ItcAvailable: d.ITCAvailable, ItcReason: d.ITCReason, PortCode: d.PortCode,
			ValuePaise: pgPaise(d.Value), TaxablePaise: pgPaise(d.Taxable),
			IgstPaise: int64(d.IGST), CgstPaise: int64(d.CGST), SgstPaise: int64(d.SGST), CessPaise: int64(d.Cess)}
	}
	if _, err := q.InsertGSTR2BDocuments(ctx, docs); err != nil {
		return err
	}
	sum := make([]dbgen.InsertGSTR2BSummaryParams, len(g.r.Summary))
	for i, l := range g.r.Summary {
		sum[i] = dbgen.InsertGSTR2BSummaryParams{FirmID: g.user.FirmID, ReadID: id, Part: l.Part, Grp: l.Group,
			Section: l.Section, IgstPaise: int64(l.IGST), CgstPaise: int64(l.CGST), SgstPaise: int64(l.SGST), CessPaise: int64(l.Cess)}
	}
	_, err = q.InsertGSTR2BSummary(ctx, sum)
	return err
}

// Taxes are four amounts in paise, as the screen shows them.
type Taxes struct {
	Taxable int64 `json:"taxablePaise"`
	IGST    int64 `json:"igstPaise"`
	CGST    int64 `json:"cgstPaise"`
	SGST    int64 `json:"sgstPaise"`
	Cess    int64 `json:"cessPaise"`
}

// gstr2bSummary counts the documents by part and section and totals the month's documents
// (part docdata, so not the rejected ones) by section.
func gstr2bSummary(r gstr2b.Return) map[string]any {
	type section struct {
		Part    string `json:"part"`
		Section string `json:"section"`
		Count   int    `json:"count"`
		Taxes
	}
	var secs []*section
	find := func(part, sec string) *section {
		for _, s := range secs {
			if s.Part == part && s.Section == sec {
				return s
			}
		}
		s := &section{Part: part, Section: sec}
		secs = append(secs, s)
		return s
	}
	for _, d := range r.Docs {
		s := find(d.Part, d.Section)
		s.Count++
		if d.Taxable != nil {
			s.Taxable += int64(*d.Taxable)
		}
		s.IGST, s.CGST, s.SGST, s.Cess = s.IGST+int64(d.IGST), s.CGST+int64(d.CGST), s.SGST+int64(d.SGST), s.Cess+int64(d.Cess)
	}
	return map[string]any{"generated": r.Generated.Format("2006-01-02"), "sections": secs, "unread": nonNil(r.Unread)}
}

type gstr1Reading struct {
	reading
	r    gstr1.Return
	data []byte
}

func (g gstr1Reading) Save(ctx context.Context, tx pgx.Tx, fileID int64) error {
	q := dbgen.New(tx)
	if err := g.checkGSTIN(ctx, q, g.r.GSTIN); err != nil {
		return err
	}
	sum := sha256.Sum256(g.data)
	if _, err := q.CreateFiledReturnFromDocument(ctx, dbgen.CreateFiledReturnFromDocumentParams{FirmID: g.user.FirmID,
		CompanyID: g.companyID, Gstin: g.r.GSTIN, Period: g.r.Period, FileSha256: sum[:], Raw: g.data,
		UploadedBy: g.user.ID, DocumentID: pgtype.Int8{Int64: fileID, Valid: true}}); err != nil {
		return err
	}
	var t Taxes
	for _, inv := range g.r.B2B {
		t.Taxable, t.IGST, t.CGST, t.SGST, t.Cess = t.Taxable+int64(inv.Taxable), t.IGST+int64(inv.IGST),
			t.CGST+int64(inv.CGST), t.SGST+int64(inv.SGST), t.Cess+int64(inv.Cess)
	}
	_, err := g.save(ctx, q, tx, fileID, KindGSTR1, g.r.GSTIN, "", map[string]any{
		"b2bInvoices": len(g.r.B2B), "b2b": t, "unregisteredGroups": len(g.r.Unreg), "notes": nonNil(g.r.Notes)})
	return err
}

type gstr3bReading struct {
	reading
	r          gstr3b.Return
	notReadWhy string // the layout was not recognised: why; the figures are typed in
}

func (g gstr3bReading) Save(ctx context.Context, tx pgx.Tx, fileID int64) error {
	q := dbgen.New(tx)
	if g.notReadWhy == "" {
		if err := g.checkGSTIN(ctx, q, g.r.GSTIN); err != nil {
			return err
		}
	}
	type cell struct {
		Table  string `json:"table"`
		Row    string `json:"row"`
		Column string `json:"column"`
		Place  string `json:"place,omitempty"`
		Label  string `json:"label"`
		Paise  *int64 `json:"paise"` // null: blank, highlighted on the screen
	}
	cells := make([]cell, len(g.r.Values))
	for i, v := range g.r.Values {
		cells[i] = cell{Table: v.Table, Row: v.Row, Column: v.Column, Place: v.Place, Label: v.Label}
		if v.Paise != nil {
			p := int64(*v.Paise)
			cells[i].Paise = &p
		}
	}
	id, err := g.save(ctx, q, tx, fileID, KindGSTR3B, g.r.GSTIN, "", map[string]any{
		"cells": cells, "blanks": g.r.Blanks(), "notFound": nonNil(g.r.NotFound), "notRecognised": g.notReadWhy})
	if err != nil {
		return err
	}
	rows := make([]dbgen.InsertGSTR3BValuesParams, len(g.r.Values))
	for i, v := range g.r.Values {
		rows[i] = dbgen.InsertGSTR3BValuesParams{FirmID: g.user.FirmID, ReadID: id, Tbl: v.Table, RowKey: v.Row,
			Col: v.Column, Place: v.Place, Label: v.Label, Paise: pgPaise(v.Paise)}
	}
	_, err = q.InsertGSTR3BValues(ctx, rows)
	return err
}

type form26asReading struct {
	reading
	st form26as.Statement
}

func (g form26asReading) Save(ctx context.Context, tx pgx.Tx, fileID int64) error {
	q := dbgen.New(tx)
	pan, err := q.CompanyPAN(ctx, dbgen.CompanyPANParams{ID: g.companyID, FirmID: g.user.FirmID})
	if errors.Is(err, pgx.ErrNoRows) {
		return companies.ErrNotFound
	}
	if err != nil {
		return err
	}
	if pan != g.st.PAN {
		return refuse("This Form %s is for PAN %s, not this company's PAN.", g.st.Form, g.st.PAN)
	}
	type deductor struct {
		Part      string `json:"part"`
		Name      string `json:"name"`
		TAN       string `json:"tan"`
		Entries   int    `json:"entries"`
		Amount    int64  `json:"amountPaise"`
		Tax       int64  `json:"taxPaise"`
		Deposited int64  `json:"depositedPaise"`
	}
	ds := make([]deductor, len(g.st.Deductors))
	var entries []dbgen.InsertTDSEntriesParams
	for i, d := range g.st.Deductors {
		ds[i] = deductor{Part: d.Part, Name: d.Name, TAN: d.TAN, Entries: len(d.Entries),
			Amount: int64(d.Amount), Tax: int64(d.Tax), Deposited: int64(d.Deposited)}
		for _, e := range d.Entries {
			entries = append(entries, dbgen.InsertTDSEntriesParams{FirmID: g.user.FirmID, Part: d.Part,
				DeductorName: d.Name, Tan: d.TAN, Section: e.Section, TransactionDate: pgDate(&e.TransactionDate),
				BookingStatus: e.Status, BookingDate: pgDate(e.BookingDate), Remarks: e.Remarks,
				AmountPaise: int64(e.Amount), TaxPaise: int64(e.Tax), DepositedPaise: int64(e.Deposited)})
		}
	}
	id, err := g.save(ctx, q, tx, fileID, KindForm26AS, "", g.st.PAN, map[string]any{
		"form": g.st.Form, "deductors": ds, "unreadParts": g.st.Unread})
	if err != nil {
		return err
	}
	for i := range entries {
		entries[i].ReadID = id
	}
	_, err = q.InsertTDSEntries(ctx, entries)
	return err
}

type salaryReading struct {
	reading
	emps []payroll.Employee
}

func (g salaryReading) Save(ctx context.Context, tx pgx.Tx, fileID int64) error {
	q := dbgen.New(tx)
	var gross money.Paise
	for _, e := range g.emps {
		gross += e.Gross
	}
	id, err := g.save(ctx, q, tx, fileID, KindSalary, "", "", map[string]any{"employees": len(g.emps), "grossPaise": int64(gross)})
	if err != nil {
		return err
	}
	rows := make([]dbgen.InsertSalaryRowsParams, len(g.emps))
	for i, e := range g.emps {
		rows[i] = dbgen.InsertSalaryRowsParams{FirmID: g.user.FirmID, ReadID: id, Position: int32(i), EmployeeCode: e.Code,
			Name: e.Name, Uan: e.UAN, EsicIp: e.ESICIP, GrossPaise: int64(e.Gross), EpfWagesPaise: int64(e.EPFWages),
			DaysPaid: int32(e.DaysPaid), NcpDays: int32(e.NCPDays), EpsMember: e.EPSMember, LastWorkingDay: pgDate(e.LastWorkingDay),
			EsicReason: e.ESICReason}
	}
	_, err = q.InsertSalaryRows(ctx, rows)
	return err
}

type itrReading struct {
	reading
	r itr.Return
}

func (g itrReading) Save(ctx context.Context, tx pgx.Tx, fileID int64) error {
	_, err := g.save(ctx, dbgen.New(tx), tx, fileID, KindITR, "", g.r.PAN, map[string]any{
		"assessmentYear": g.r.AssessmentYear, "pan": g.r.PAN, "rupees": g.r.Rupees})
	return err
}

type notRead struct {
	reading
	why string
}

func (n notRead) Save(ctx context.Context, tx pgx.Tx, fileID int64) error {
	_, err := n.save(ctx, dbgen.New(tx), tx, fileID, KindNotRead, "", "", map[string]any{"reason": n.why})
	return err
}

// Read is what was read from one current file, for the Portal data tab.
type Read struct {
	ID         int64           `json:"id"`
	DocumentID int64           `json:"documentId"`
	Code       string          `json:"code"`
	FileName   string          `json:"fileName"`
	Kind       string          `json:"kind"`
	GSTIN      string          `json:"gstin"`
	PAN        string          `json:"pan"`
	Period     string          `json:"period"`
	Summary    json.RawMessage `json:"summary"`
	ReadBy     string          `json:"readBy"`
	ReadAt     time.Time       `json:"readAt"`
	Check      *GSTR3BCheck    `json:"check,omitempty"` // filed GSTR-3B: the newest check of its figures
}

// List returns what was read from the company's current files, newest period first.
func (s *Service) List(ctx context.Context, u auth.User, companyID int64) ([]Read, error) {
	q := dbgen.New(s.pool)
	ok, err := q.CompanyInFirm(ctx, dbgen.CompanyInFirmParams{ID: companyID, FirmID: u.FirmID})
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, companies.ErrNotFound
	}
	rows, err := q.CurrentPortalReads(ctx, dbgen.CurrentPortalReadsParams{CompanyID: companyID, FirmID: u.FirmID})
	if err != nil {
		return nil, err
	}
	out := make([]Read, len(rows))
	for i, r := range rows {
		out[i] = Read{ID: r.ID, DocumentID: r.DocumentID, Code: r.DocumentCode, FileName: r.OriginalName, Kind: r.Kind,
			GSTIN: r.Gstin, PAN: r.Pan, Period: r.Period, Summary: r.Summary, ReadBy: r.ReadByName, ReadAt: r.ReadAt.Time}
		if r.Kind == KindGSTR3B {
			if out[i].Check, err = latestCheck(ctx, q, r.ID); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

func pgDate(t *time.Time) pgtype.Date {
	if t == nil {
		return pgtype.Date{}
	}
	return pgtype.Date{Time: *t, Valid: true}
}

func pgPaise(p *money.Paise) pgtype.Int8 {
	if p == nil {
		return pgtype.Int8{}
	}
	return pgtype.Int8{Int64: int64(*p), Valid: true}
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}
