package tally

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/dbgen"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/money"
)

// NewVoucher is a voucher to create in Tally (plan 2.4). Lines are signed as Tally signs them:
// debits negative, credits positive; they must add up to zero.
type NewVoucher struct {
	Type          string // a voucher type in Tally, such as Journal or Purchase
	Date          time.Time
	Reference     string // e.g. the supplier's invoice number; "" for none
	ReferenceDate time.Time
	Party         string // the party ledger; "" for none
	PartyGSTIN    string
	Narration     string // carries the app's tag, so the voucher can be found and reversed
	Lines         []Line
}

// ImportResult is Tally's answer to an import.
type ImportResult struct {
	Created, Altered, Deleted, Errors int
	LastVoucherID                     int64 // the master ID of the last voucher Tally made
	LineErrors                        []string
}

// ErrNotBalanced is returned for a voucher whose debits and credits differ.
var ErrNotBalanced = errors.New("tally: the voucher's debits and credits differ")

// VoucherXML is the import request that creates v in the company: what the push preview shows.
func VoucherXML(company string, v NewVoucher) (string, error) {
	var sum money.Paise
	for _, l := range v.Lines {
		sum += l.Amount
	}
	if sum != 0 || len(v.Lines) < 2 {
		return "", ErrNotBalanced
	}
	var b strings.Builder
	b.WriteString(`<ENVELOPE><HEADER><TALLYREQUEST>Import Data</TALLYREQUEST></HEADER><BODY><IMPORTDATA><REQUESTDESC>`)
	b.WriteString(`<REPORTNAME>Vouchers</REPORTNAME><STATICVARIABLES><SVCURRENTCOMPANY>` + esc(company) + `</SVCURRENTCOMPANY>`)
	b.WriteString(`</STATICVARIABLES></REQUESTDESC><REQUESTDATA><TALLYMESSAGE xmlns:UDF="TallyUDF">`)
	b.WriteString("\n" + `<VOUCHER VCHTYPE="` + esc(v.Type) + `" ACTION="Create" OBJVIEW="Accounting Voucher View">` + "\n")
	field := func(name, value string) {
		if value != "" {
			indent := name[:len(name)-len(strings.TrimLeft(name, " "))]
			name = strings.TrimLeft(name, " ")
			b.WriteString(indent + " <" + name + ">" + esc(value) + "</" + name + ">\n")
		}
	}
	field("DATE", tallyDate(v.Date))
	field("VOUCHERTYPENAME", v.Type)
	field("PERSISTEDVIEW", "Accounting Voucher View")
	field("REFERENCE", v.Reference)
	if !v.ReferenceDate.IsZero() {
		field("REFERENCEDATE", tallyDate(v.ReferenceDate))
	}
	field("PARTYLEDGERNAME", v.Party)
	field("PARTYGSTIN", v.PartyGSTIN)
	field("NARRATION", v.Narration)
	for _, l := range v.Lines {
		b.WriteString(" <ALLLEDGERENTRIES.LIST>\n")
		field(" LEDGERNAME", l.Ledger)
		deemed := "No"
		if l.Amount < 0 {
			deemed = "Yes"
		}
		field(" ISDEEMEDPOSITIVE", deemed)
		field(" AMOUNT", plain(l.Amount))
		// The party's line is a new bill under the reference, as Tally makes one by hand.
		if v.Party != "" && l.Ledger == v.Party && v.Reference != "" {
			b.WriteString("  <BILLALLOCATIONS.LIST>\n")
			field("  NAME", v.Reference)
			field("  BILLTYPE", "New Ref")
			field("  AMOUNT", plain(l.Amount))
			b.WriteString("  </BILLALLOCATIONS.LIST>\n")
		}
		b.WriteString(" </ALLLEDGERENTRIES.LIST>\n")
	}
	b.WriteString(`</VOUCHER>` + "\n" + `</TALLYMESSAGE></REQUESTDATA></IMPORTDATA></BODY></ENVELOPE>`)
	return b.String(), nil
}

// plain writes an amount as Tally reads it: rupees, no grouping ("-1180.00").
func plain(p money.Paise) string { return strings.ReplaceAll(p.String(), ",", "") }

// importReply is Tally's <RESPONSE> to an import.
type importReply struct {
	Created   string   `xml:"CREATED"`
	Altered   string   `xml:"ALTERED"`
	Deleted   string   `xml:"DELETED"`
	Errors    string   `xml:"ERRORS"`
	LastVchID string   `xml:"LASTVCHID"`
	LineError []string `xml:"LINEERROR"`
}

// err is nil: a refused voucher is reported in the result, so it can be logged with Tally's words.
func (importReply) err() error { return nil }

// Import sends an import request (from VoucherXML) and returns Tally's answer. A voucher Tally
// refused is not an error here: the result says so, with Tally's reasons.
func (c *Client) Import(ctx context.Context, request string) (ImportResult, error) {
	var reply importReply
	if err := c.export(ctx, request, &reply); err != nil {
		return ImportResult{}, err
	}
	var res ImportResult
	var err error
	for _, n := range []struct {
		s string
		p *int
	}{{reply.Created, &res.Created}, {reply.Altered, &res.Altered}, {reply.Deleted, &res.Deleted}, {reply.Errors, &res.Errors}} {
		v, e := number(n.s)
		err = errors.Join(err, e)
		*n.p = int(v)
	}
	res.LastVoucherID, _ = number(reply.LastVchID)
	for _, l := range reply.LineError {
		if l = text(l); l != "" {
			res.LineErrors = append(res.LineErrors, l)
		}
	}
	if err != nil {
		return ImportResult{}, fmt.Errorf("tally: import reply: %w", err)
	}
	return res, nil
}

// PushPreview is the request a push of v would send to the linked company: the preview the CA
// approves. Tally is not contacted.
func (s *Service) PushPreview(ctx context.Context, u auth.User, companyID int64, v NewVoucher) (string, error) {
	link, err := s.link(ctx, u, companyID)
	if err != nil {
		return "", err
	}
	return VoucherXML(link.TallyName, v)
}

// Push creates v in the linked Tally company, after checking that Tally has that company open.
// It returns the request sent and Tally's answer; a voucher Tally refused is not an error.
func (s *Service) Push(ctx context.Context, u auth.User, companyID int64, v NewVoucher) (string, ImportResult, error) {
	ctx = WithFirm(ctx, u.FirmID)
	link, err := s.link(ctx, u, companyID)
	if err != nil {
		return "", ImportResult{}, err
	}
	req, err := VoucherXML(link.TallyName, v)
	if err != nil {
		return "", ImportResult{}, err
	}
	open, err := s.client.Companies(ctx)
	if err != nil {
		return req, ImportResult{}, err
	}
	found := false
	for _, c := range open {
		found = found || (c.GUID == link.TallyGuid && c.Name == link.TallyName)
	}
	if !found {
		return req, ImportResult{}, fmt.Errorf("%w: open %q in TallyPrime and push again", ErrNotOpen, link.TallyName)
	}
	res, err := s.client.Import(ctx, req)
	return req, res, err
}

func (s *Service) link(ctx context.Context, u auth.User, companyID int64) (dbgen.TallyLinkRow, error) {
	if err := s.checkCompany(ctx, u, companyID); err != nil {
		return dbgen.TallyLinkRow{}, err
	}
	link, err := dbgen.New(s.pool).TallyLink(ctx, dbgen.TallyLinkParams{CompanyID: companyID, FirmID: u.FirmID})
	if errors.Is(err, pgx.ErrNoRows) {
		return dbgen.TallyLinkRow{}, ErrNotLinked
	}
	return link, err
}
