// Package tally reads books from TallyPrime's built-in HTTP server (plan 2.1, 2.2).
//
// The request and reply formats here were written from Tally's documented XML export and
// have not yet been checked against a real TallyPrime: "needs real-Tally check".
package tally

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/money"
)

// Client talks to one TallyPrime HTTP server (default port 9000). Tally must be open with the
// company loaded; requests go to the company that is currently active in Tally.
type Client struct {
	url  string
	http *http.Client
}

func NewClient(url string) *Client {
	return &Client{url: url, http: &http.Client{Timeout: 2 * time.Minute}}
}

// Ledger is a Tally ledger master.
type Ledger struct {
	Name         string
	PrimaryGroup string // e.g. "Sales Accounts", "Duties & Taxes", "Sundry Debtors"
	DutyHead     string // GST duty head of a tax ledger: "IGST", "CGST", "SGST/UTGST" or "Cess"
	RateBP       int64  // the ledger's own rate in basis points (CGST 9% = 900); 0 when none
	PartyGSTIN   string
	StateName    string
}

// Voucher is a Tally voucher with its ledger lines.
type Voucher struct {
	GUID          string
	Type          string
	Number        string
	Date          time.Time
	PartyName     string
	PartyGSTIN    string
	PlaceOfSupply string // state name as Tally gives it
	Cancelled     bool
	Lines         []Line
}

// Line is one ledger entry. Debits are negative and credits positive, as Tally signs them.
type Line struct {
	Ledger string
	Amount money.Paise
}

const ledgersRequest = `<ENVELOPE><HEADER><VERSION>1</VERSION><TALLYREQUEST>Export</TALLYREQUEST>` +
	`<TYPE>Collection</TYPE><ID>CALedgers</ID></HEADER><BODY><DESC><STATICVARIABLES>` +
	`<SVEXPORTFORMAT>$$SysName:XML</SVEXPORTFORMAT></STATICVARIABLES><TDL><TDLMESSAGE>` +
	`<COLLECTION NAME="CALedgers" ISMODIFY="No"><TYPE>Ledger</TYPE>` +
	`<FETCH>Name, Parent, GSTDutyHead, RateOfTaxCalculation, PartyGSTIN, LedStateName</FETCH>` +
	`<COMPUTE>PrimaryGroup: $_PrimaryGroup</COMPUTE></COLLECTION>` +
	`</TDLMESSAGE></TDL></DESC></BODY></ENVELOPE>`

const vouchersRequest = `<ENVELOPE><HEADER><VERSION>1</VERSION><TALLYREQUEST>Export</TALLYREQUEST>` +
	`<TYPE>Collection</TYPE><ID>CASalesVouchers</ID></HEADER><BODY><DESC><STATICVARIABLES>` +
	`<SVEXPORTFORMAT>$$SysName:XML</SVEXPORTFORMAT><SVFROMDATE>%s</SVFROMDATE><SVTODATE>%s</SVTODATE>` +
	`</STATICVARIABLES><TDL><TDLMESSAGE>` +
	`<COLLECTION NAME="CASalesVouchers" ISMODIFY="No"><TYPE>Voucher</TYPE>` +
	`<FETCH>GUID, Date, VoucherTypeName, VoucherNumber, PartyLedgerName, PartyGSTIN, PlaceOfSupply, ` +
	`IsCancelled, AllLedgerEntries.LedgerName, AllLedgerEntries.Amount</FETCH>` +
	`<FILTER>CAIsSales</FILTER></COLLECTION>` +
	`<SYSTEM TYPE="Formulae" NAME="CAIsSales">$$IsSales:$VoucherTypeName</SYSTEM>` +
	`</TDLMESSAGE></TDL></DESC></BODY></ENVELOPE>`

// Ledgers returns every ledger master of the active company.
func (c *Client) Ledgers(ctx context.Context) ([]Ledger, error) {
	var reply struct {
		envelopeStatus
		Ledgers []struct {
			Name         string `xml:"NAME,attr"`
			PrimaryGroup string `xml:"PRIMARYGROUP"`
			DutyHead     string `xml:"GSTDUTYHEAD"`
			Rate         string `xml:"RATEOFTAXCALCULATION"`
			PartyGSTIN   string `xml:"PARTYGSTIN"`
			StateName    string `xml:"LEDSTATENAME"`
		} `xml:"BODY>DATA>COLLECTION>LEDGER"`
	}
	if err := c.export(ctx, ledgersRequest, &reply); err != nil {
		return nil, err
	}
	out := make([]Ledger, 0, len(reply.Ledgers))
	for _, l := range reply.Ledgers {
		var rate money.Paise
		if r := strings.TrimSpace(l.Rate); r != "" {
			var err error
			// A rate has at most two decimals, like an amount, so money.Parse gives basis points.
			if rate, err = money.Parse(r); err != nil {
				return nil, fmt.Errorf("tally: ledger %q has rate %q: %w", l.Name, l.Rate, err)
			}
		}
		out = append(out, Ledger{
			Name: l.Name, PrimaryGroup: strings.TrimSpace(l.PrimaryGroup), DutyHead: strings.TrimSpace(l.DutyHead),
			RateBP: int64(rate), PartyGSTIN: strings.ToUpper(strings.TrimSpace(l.PartyGSTIN)),
			StateName: strings.TrimSpace(l.StateName),
		})
	}
	return out, nil
}

// SalesVouchers returns the sales vouchers dated from..to (inclusive), cancelled ones included.
func (c *Client) SalesVouchers(ctx context.Context, from, to time.Time) ([]Voucher, error) {
	var reply struct {
		envelopeStatus
		Vouchers []struct {
			GUID          string `xml:"GUID"`
			Date          string `xml:"DATE"`
			Type          string `xml:"VOUCHERTYPENAME"`
			Number        string `xml:"VOUCHERNUMBER"`
			PartyName     string `xml:"PARTYLEDGERNAME"`
			PartyGSTIN    string `xml:"PARTYGSTIN"`
			PlaceOfSupply string `xml:"PLACEOFSUPPLY"`
			Cancelled     string `xml:"ISCANCELLED"`
			Lines         []struct {
				Ledger string `xml:"LEDGERNAME"`
				Amount string `xml:"AMOUNT"`
			} `xml:"ALLLEDGERENTRIES.LIST"`
		} `xml:"BODY>DATA>COLLECTION>VOUCHER"`
	}
	req := fmt.Sprintf(vouchersRequest, from.Format("20060102"), to.Format("20060102"))
	if err := c.export(ctx, req, &reply); err != nil {
		return nil, err
	}
	out := make([]Voucher, 0, len(reply.Vouchers))
	for _, v := range reply.Vouchers {
		d, err := time.Parse("20060102", strings.TrimSpace(v.Date))
		if err != nil {
			return nil, fmt.Errorf("tally: voucher %q has date %q", v.Number, v.Date)
		}
		vch := Voucher{
			GUID: strings.TrimSpace(v.GUID), Type: strings.TrimSpace(v.Type), Number: strings.TrimSpace(v.Number),
			Date: d, PartyName: strings.TrimSpace(v.PartyName),
			PartyGSTIN:    strings.ToUpper(strings.TrimSpace(v.PartyGSTIN)),
			PlaceOfSupply: strings.TrimSpace(v.PlaceOfSupply),
			Cancelled:     strings.EqualFold(strings.TrimSpace(v.Cancelled), "Yes"),
		}
		for _, l := range v.Lines {
			amt, err := money.Parse(l.Amount)
			if err != nil {
				return nil, fmt.Errorf("tally: voucher %q, ledger %q has amount %q", v.Number, l.Ledger, l.Amount)
			}
			vch.Lines = append(vch.Lines, Line{Ledger: strings.TrimSpace(l.Ledger), Amount: amt})
		}
		out = append(out, vch)
	}
	return out, nil
}

// envelopeStatus holds the parts of every Tally reply that report failure.
type envelopeStatus struct {
	Status    string   `xml:"HEADER>STATUS"`
	LineError []string `xml:"BODY>DATA>LINEERROR"`
}

func (e envelopeStatus) err() error {
	if len(e.LineError) > 0 {
		return fmt.Errorf("tally: %s", strings.Join(e.LineError, "; "))
	}
	if strings.TrimSpace(e.Status) == "0" {
		return errors.New("tally: the request failed (status 0)")
	}
	return nil
}

func (c *Client) export(ctx context.Context, body string, reply interface{ err() error }) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, strings.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "text/xml")
	res, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("tally: cannot reach %s; is TallyPrime open with its HTTP server on? %w", c.url, err)
	}
	defer func() { _ = res.Body.Close() }()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		return fmt.Errorf("tally: read reply: %w", err)
	}
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("tally: HTTP %d", res.StatusCode)
	}
	if err := xml.NewDecoder(bytes.NewReader(data)).Decode(reply); err != nil {
		return fmt.Errorf("tally: reply is not the expected XML: %w", err)
	}
	return reply.err()
}
