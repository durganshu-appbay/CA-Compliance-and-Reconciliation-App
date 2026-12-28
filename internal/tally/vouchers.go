package tally

import (
	"context"
	"fmt"
	"time"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/money"
)

// Voucher is a Tally voucher with its ledger lines and stock lines.
type Voucher struct {
	GUID          string
	MasterID      int64
	AlterID       int64
	Date          time.Time
	Type          string // the voucher type's own name, which may be a custom one
	BaseType      string // the built-in type it belongs to: Sales, Purchase, Journal, ...
	Number        string
	Reference     string // e.g. the supplier's invoice number
	ReferenceDate time.Time
	PartyName     string
	PartyGSTIN    string
	PlaceOfSupply string // state name as Tally gives it
	Narration     string
	Cancelled     bool
	Optional      bool
	Lines         []Line
	Items         []ItemLine
}

// Line is one ledger entry. Debits are negative and credits positive, as Tally signs them.
type Line struct {
	Ledger string
	Amount money.Paise
	Bills  []Bill
}

// Bill is a bill reference on a party line.
type Bill struct {
	Name         string
	Type         string // New Ref, Agst Ref, Advance, On Account
	CreditPeriod string // as Tally wrote it, e.g. "30 Days"; "" when none
	Amount       money.Paise
}

// ItemLine is a stock line. Quantity and rate are kept as Tally wrote them.
type ItemLine struct {
	Item     string
	Quantity string
	Rate     string
	Amount   money.Paise
	Ledger   string // the sales or purchase ledger the line is booked to
}

// VoucherID is the least needed to see which vouchers exist.
type VoucherID struct {
	GUID    string
	AlterID int64
}

var voucherFetch = []string{
	"GUID", "MasterID", "AlterID", "Date", "VoucherTypeName", "VoucherNumber", "Reference", "ReferenceDate",
	"PartyLedgerName", "PartyGSTIN", "PlaceOfSupply", "Narration", "IsCancelled", "IsOptional",
	"AllLedgerEntries.LedgerName", "AllLedgerEntries.Amount", "AllLedgerEntries.BillAllocations.Name",
	"AllLedgerEntries.BillAllocations.BillType", "AllLedgerEntries.BillAllocations.Amount",
	"AllLedgerEntries.BillAllocations.BillCreditPeriod",
	"AllInventoryEntries.StockItemName", "AllInventoryEntries.ActualQty", "AllInventoryEntries.Rate",
	"AllInventoryEntries.Amount", "AllInventoryEntries.AccountingAllocations.LedgerName",
}

// Vouchers returns the vouchers dated from (inclusive) to before to, both the 1st of a month,
// whose alteration number is above after (0 for all of them).
func (c *Client) Vouchers(ctx context.Context, company string, from, to time.Time, after int64) ([]Voucher, error) {
	if err := checkLimits(from, to); err != nil {
		return nil, err
	}
	var reply struct {
		envelopeStatus
		Vouchers []struct {
			GUID          string `xml:"GUID"`
			MasterID      string `xml:"MASTERID"`
			AlterID       string `xml:"ALTERID"`
			Date          string `xml:"DATE"`
			Type          string `xml:"VOUCHERTYPENAME"`
			BaseType      string `xml:"BASETYPE"`
			Number        string `xml:"VOUCHERNUMBER"`
			Reference     string `xml:"REFERENCE"`
			ReferenceDate string `xml:"REFERENCEDATE"`
			PartyName     string `xml:"PARTYLEDGERNAME"`
			PartyGSTIN    string `xml:"PARTYGSTIN"`
			PlaceOfSupply string `xml:"PLACEOFSUPPLY"`
			Narration     string `xml:"NARRATION"`
			Cancelled     string `xml:"ISCANCELLED"`
			Optional      string `xml:"ISOPTIONAL"`
			Lines         []struct {
				Ledger string `xml:"LEDGERNAME"`
				Amount string `xml:"AMOUNT"`
				Bills  []struct {
					Name   string `xml:"NAME"`
					Type   string `xml:"BILLTYPE"`
					Period string `xml:"BILLCREDITPERIOD"`
					Amount string `xml:"AMOUNT"`
				} `xml:"BILLALLOCATIONS.LIST"`
			} `xml:"ALLLEDGERENTRIES.LIST"`
			Items []struct {
				Item     string `xml:"STOCKITEMNAME"`
				Quantity string `xml:"ACTUALQTY"`
				Rate     string `xml:"RATE"`
				Amount   string `xml:"AMOUNT"`
				Ledgers  []struct {
					Ledger string `xml:"LEDGERNAME"`
				} `xml:"ACCOUNTINGALLOCATIONS.LIST"`
			} `xml:"ALLINVENTORYENTRIES.LIST"`
		} `xml:"BODY>DATA>COLLECTION>VOUCHER"`
	}
	filter := inRange(from, to)
	if after > 0 {
		filter = fmt.Sprintf("$AlterID > %d AND ", after) + filter
	}
	id := fmt.Sprintf("CA Vouchers %s %s after %d", tallyDate(from), tallyDate(to), after)
	req := request(id, company, "Voucher", voucherFetch, "BaseType: $Parent:VoucherType:$VoucherTypeName", filter)
	if err := c.export(ctx, req, &reply); err != nil {
		return nil, err
	}
	out := make([]Voucher, 0, len(reply.Vouchers))
	for _, r := range reply.Vouchers {
		v := Voucher{GUID: text(r.GUID), Type: text(r.Type), BaseType: text(r.BaseType), Number: text(r.Number),
			Reference: text(r.Reference), PartyName: text(r.PartyName), PartyGSTIN: text(r.PartyGSTIN),
			PlaceOfSupply: text(r.PlaceOfSupply), Narration: text(r.Narration),
			Cancelled: yes(r.Cancelled), Optional: yes(r.Optional)}
		bad := func(what string) error {
			return fmt.Errorf("tally: voucher %s: unreadable %s", v.GUID, what)
		}
		var err error
		if v.MasterID, err = number(r.MasterID); err != nil {
			return nil, bad("master ID")
		}
		if v.AlterID, err = number(r.AlterID); err != nil {
			return nil, bad("alteration number")
		}
		if v.Date, err = date(r.Date); err != nil || v.Date.IsZero() {
			return nil, bad("date")
		}
		if v.ReferenceDate, err = date(r.ReferenceDate); err != nil {
			return nil, bad("reference date")
		}
		if v.BaseType == "" {
			v.BaseType = v.Type
		}
		for _, l := range r.Lines {
			line := Line{Ledger: text(l.Ledger)}
			if line.Ledger == "" {
				continue // Tally sends an empty list when there is none
			}
			if line.Amount, err = amount(l.Amount); err != nil {
				return nil, bad("amount")
			}
			for _, b := range l.Bills {
				bill := Bill{Name: text(b.Name), Type: text(b.Type), CreditPeriod: text(b.Period)}
				if bill.Amount, err = amount(b.Amount); err != nil {
					return nil, bad("bill amount")
				}
				if bill.Name != "" || bill.Type != "" {
					line.Bills = append(line.Bills, bill)
				}
			}
			v.Lines = append(v.Lines, line)
		}
		for _, it := range r.Items {
			item := ItemLine{Item: text(it.Item), Quantity: text(it.Quantity), Rate: text(it.Rate)}
			if item.Item == "" {
				continue // Tally sends an empty list when there is none
			}
			if item.Amount, err = amount(it.Amount); err != nil {
				return nil, bad("stock line amount")
			}
			if len(it.Ledgers) > 0 {
				item.Ledger = text(it.Ledgers[0].Ledger)
			}
			v.Items = append(v.Items, item)
		}
		out = append(out, v)
	}
	return out, nil
}

// VoucherIDs lists every voucher dated from (inclusive) to before to, both the 1st of a month.
// A voucher stored by the app but missing here was deleted in Tally (or moved out of the dates).
func (c *Client) VoucherIDs(ctx context.Context, company string, from, to time.Time) ([]VoucherID, error) {
	if err := checkLimits(from, to); err != nil {
		return nil, err
	}
	var reply struct {
		envelopeStatus
		Vouchers []struct {
			GUID    string `xml:"GUID"`
			AlterID string `xml:"ALTERID"`
		} `xml:"BODY>DATA>COLLECTION>VOUCHER"`
	}
	id := fmt.Sprintf("CA VoucherIDs %s %s", tallyDate(from), tallyDate(to))
	if err := c.export(ctx, request(id, company, "Voucher", []string{"GUID", "AlterID"}, "", inRange(from, to)), &reply); err != nil {
		return nil, err
	}
	out := make([]VoucherID, 0, len(reply.Vouchers))
	for _, r := range reply.Vouchers {
		alter, err := number(r.AlterID)
		if err != nil {
			return nil, fmt.Errorf("tally: voucher %s: unreadable alteration number", text(r.GUID))
		}
		out = append(out, VoucherID{GUID: text(r.GUID), AlterID: alter})
	}
	return out, nil
}

func checkLimits(from, to time.Time) error {
	if !from.Equal(monthStart(from)) || !to.Equal(monthStart(to)) || !from.Before(to) {
		return fmt.Errorf("tally: date limits must be the 1st of a month, from before to (got %s, %s)",
			from.Format(time.DateOnly), to.Format(time.DateOnly))
	}
	return nil
}
