package tally

import (
	"context"
	"fmt"
	"time"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/money"
)

// Company is a company open in TallyPrime.
type Company struct {
	Name      string
	GUID      string
	State     string
	BooksFrom time.Time
	// VoucherMark is Tally's highest voucher alteration number: it grows with every voucher
	// that is created or altered.
	VoucherMark int64
}

// Group is a Tally account group.
type Group struct {
	GUID         string
	Name         string
	Parent       string // "" under Primary
	PrimaryGroup string // the reserved group at the top of its tree, e.g. "Sundry Debtors"
	IsRevenue    bool
	AlterID      int64
}

// Ledger is a Tally ledger master.
type Ledger struct {
	GUID         string
	Name         string
	Parent       string
	PrimaryGroup string
	Opening      money.Paise // at the start of the books; debit negative
	PAN          string
	GSTIN        string // the latest registration; "" when none
	GSTRegType   string
	State        string
	TaxType      string // Duties & Taxes ledgers: GST, TDS, TCS, Others
	DutyHead     string // GST duty head: IGST, CGST, SGST/UTGST, Cess
	BillWise     bool
	AlterID      int64
	GSTRates     []GSTRate
}

// StockItem is a Tally stock item.
type StockItem struct {
	GUID     string
	Name     string
	Parent   string
	Unit     string
	AlterID  int64
	GSTRates []GSTRate
}

// GSTRate is the GST detail of a ledger or stock item from a date. Rates are basis points.
type GSTRate struct {
	From       time.Time
	Taxability string
	HSN        string
	IGST       int64
	CGST       int64
	SGST       int64
}

// Companies lists the companies open in TallyPrime.
func (c *Client) Companies(ctx context.Context) ([]Company, error) {
	var reply struct {
		envelopeStatus
		Companies []struct {
			Name      string `xml:"NAME,attr"`
			GUID      string `xml:"GUID"`
			State     string `xml:"STATENAME"`
			BooksFrom string `xml:"BOOKSFROM"`
			Mark      string `xml:"ALTVCHID"`
		} `xml:"BODY>DATA>COLLECTION>COMPANY"`
	}
	req := request("CA Companies", "", "Company", []string{"Name", "GUID", "StateName", "BooksFrom", "AltVchID"}, "", "")
	if err := c.export(ctx, req, &reply); err != nil {
		return nil, err
	}
	out := make([]Company, 0, len(reply.Companies))
	for _, r := range reply.Companies {
		from, err1 := date(r.BooksFrom)
		mark, err2 := number(r.Mark)
		if err1 != nil || err2 != nil {
			return nil, fmt.Errorf("tally: company %q: unreadable books-from date or alteration number", r.Name)
		}
		out = append(out, Company{Name: text(r.Name), GUID: text(r.GUID), State: text(r.State), BooksFrom: from, VoucherMark: mark})
	}
	return out, nil
}

// Groups returns every account group of the company.
func (c *Client) Groups(ctx context.Context, company string) ([]Group, error) {
	var reply struct {
		envelopeStatus
		Groups []struct {
			Name         string `xml:"NAME,attr"`
			GUID         string `xml:"GUID"`
			Parent       string `xml:"PARENT"`
			PrimaryGroup string `xml:"PRIMARYGROUP"`
			IsRevenue    string `xml:"ISREVENUE"`
			AlterID      string `xml:"ALTERID"`
		} `xml:"BODY>DATA>COLLECTION>GROUP"`
	}
	req := request("CA Groups", company, "Group", []string{"Name", "GUID", "Parent", "IsRevenue", "AlterID"},
		"PrimaryGroup: $_PrimaryGroup", "")
	if err := c.export(ctx, req, &reply); err != nil {
		return nil, err
	}
	out := make([]Group, 0, len(reply.Groups))
	for _, r := range reply.Groups {
		alter, err := number(r.AlterID)
		if err != nil {
			return nil, fmt.Errorf("tally: group %q: unreadable alteration number", r.Name)
		}
		out = append(out, Group{GUID: text(r.GUID), Name: text(r.Name), Parent: parent(r.Parent),
			PrimaryGroup: text(r.PrimaryGroup), IsRevenue: yes(r.IsRevenue), AlterID: alter})
	}
	return out, nil
}

type gstDetailsXML struct {
	From       string `xml:"APPLICABLEFROM"`
	HSN        string `xml:"HSNCODE"`
	Taxability string `xml:"TAXABILITY"`
	States     []struct {
		State string `xml:"STATENAME"`
		Rates []struct {
			Head string `xml:"GSTRATEDUTYHEAD"`
			Rate string `xml:"GSTRATE"`
		} `xml:"RATEDETAILS.LIST"`
	} `xml:"STATEWISEDETAILS.LIST"`
}

// gstRates reads a master's GST details. Only the rates for "Any" state are read: the app has
// not seen state-wise rates in Tally yet.
func gstRates(list []gstDetailsXML) ([]GSTRate, error) {
	var out []GSTRate
	for _, d := range list {
		from, err := date(d.From)
		if err != nil {
			return nil, err
		}
		if from.IsZero() {
			continue // an empty list: no GST details
		}
		r := GSTRate{From: from, Taxability: text(d.Taxability), HSN: text(d.HSN)}
		for _, s := range d.States {
			if st := text(s.State); st != "Any" && st != "" {
				continue
			}
			for _, rate := range s.Rates {
				bp, err := basisPoints(rate.Rate)
				if err != nil {
					return nil, err
				}
				switch text(rate.Head) {
				case "IGST":
					r.IGST = bp
				case "CGST":
					r.CGST = bp
				case "SGST/UTGST":
					r.SGST = bp
				}
			}
		}
		out = append(out, r)
	}
	return out, nil
}

// Ledgers returns every ledger master of the company.
func (c *Client) Ledgers(ctx context.Context, company string) ([]Ledger, error) {
	var reply struct {
		envelopeStatus
		Ledgers []struct {
			Name         string `xml:"NAME,attr"`
			GUID         string `xml:"GUID"`
			Parent       string `xml:"PARENT"`
			PrimaryGroup string `xml:"PRIMARYGROUP"`
			Opening      string `xml:"OPENINGBALANCE"`
			PAN          string `xml:"INCOMETAXNUMBER"`
			TaxType      string `xml:"TAXTYPE"`
			DutyHead     string `xml:"GSTDUTYHEAD"`
			BillWise     string `xml:"ISBILLWISEON"`
			LedState     string `xml:"LEDSTATENAME"`
			AlterID      string `xml:"ALTERID"`
			Registration []struct {
				From  string `xml:"APPLICABLEFROM"`
				Type  string `xml:"GSTREGISTRATIONTYPE"`
				State string `xml:"PLACEOFSUPPLY"`
				GSTIN string `xml:"GSTIN"`
			} `xml:"LEDGSTREGDETAILS.LIST"`
			Mailing []struct {
				From  string `xml:"APPLICABLEFROM"`
				State string `xml:"STATE"`
			} `xml:"LEDMAILINGDETAILS.LIST"`
			GST []gstDetailsXML `xml:"GSTDETAILS.LIST"`
		} `xml:"BODY>DATA>COLLECTION>LEDGER"`
	}
	req := request("CA Ledgers", company, "Ledger", []string{"Name", "GUID", "Parent", "OpeningBalance",
		"IncomeTaxNumber", "TaxType", "GSTDutyHead", "IsBillWiseOn", "LedStateName", "AlterID",
		"LedGSTRegDetails.*", "LedMailingDetails.*", "GSTDetails.*"}, "PrimaryGroup: $_PrimaryGroup", "")
	if err := c.export(ctx, req, &reply); err != nil {
		return nil, err
	}
	out := make([]Ledger, 0, len(reply.Ledgers))
	for _, r := range reply.Ledgers {
		opening, err1 := amount(r.Opening)
		alter, err2 := number(r.AlterID)
		rates, err3 := gstRates(r.GST)
		if err1 != nil || err2 != nil || err3 != nil {
			return nil, fmt.Errorf("tally: ledger %q: unreadable opening balance, alteration number or GST rate", r.Name)
		}
		l := Ledger{GUID: text(r.GUID), Name: text(r.Name), Parent: parent(r.Parent), PrimaryGroup: text(r.PrimaryGroup),
			Opening: opening, PAN: text(r.PAN), TaxType: text(r.TaxType), DutyHead: text(r.DutyHead),
			BillWise: yes(r.BillWise), State: text(r.LedState), AlterID: alter, GSTRates: rates}
		// The latest dated registration and mailing details apply now.
		var regFrom, mailFrom string
		for _, g := range r.Registration {
			if f := text(g.From); f >= regFrom && (text(g.GSTIN) != "" || text(g.Type) != "") {
				regFrom, l.GSTIN, l.GSTRegType = f, text(g.GSTIN), text(g.Type)
				if s := text(g.State); s != "" && l.State == "" {
					l.State = s
				}
			}
		}
		for _, m := range r.Mailing {
			if f := text(m.From); f >= mailFrom && text(m.State) != "" {
				mailFrom, l.State = f, text(m.State)
			}
		}
		out = append(out, l)
	}
	return out, nil
}

// StockItems returns every stock item of the company.
func (c *Client) StockItems(ctx context.Context, company string) ([]StockItem, error) {
	var reply struct {
		envelopeStatus
		Items []struct {
			Name    string          `xml:"NAME,attr"`
			GUID    string          `xml:"GUID"`
			Parent  string          `xml:"PARENT"`
			Unit    string          `xml:"BASEUNITS"`
			AlterID string          `xml:"ALTERID"`
			GST     []gstDetailsXML `xml:"GSTDETAILS.LIST"`
		} `xml:"BODY>DATA>COLLECTION>STOCKITEM"`
	}
	req := request("CA StockItems", company, "StockItem", []string{"Name", "GUID", "Parent", "BaseUnits", "AlterID", "GSTDetails.*"}, "", "")
	if err := c.export(ctx, req, &reply); err != nil {
		return nil, err
	}
	out := make([]StockItem, 0, len(reply.Items))
	for _, r := range reply.Items {
		alter, err1 := number(r.AlterID)
		rates, err2 := gstRates(r.GST)
		if err1 != nil || err2 != nil {
			return nil, fmt.Errorf("tally: stock item %q: unreadable alteration number or GST rate", r.Name)
		}
		out = append(out, StockItem{GUID: text(r.GUID), Name: text(r.Name), Parent: parent(r.Parent),
			Unit: text(r.Unit), AlterID: alter, GSTRates: rates})
	}
	return out, nil
}
