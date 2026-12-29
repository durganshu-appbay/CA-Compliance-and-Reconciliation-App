package gstr1

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/books"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/money"
)

// Invented vouchers. Amounts as Tally signs them: credit positive.
func sale(num, pos, partyGSTIN string, taxable, igst money.Paise) books.Voucher {
	return books.Voucher{ID: 1, BaseType: "Sales", Type: "Sales", Number: num, Date: time.Date(2026, 4, 10, 0, 0, 0, 0, time.UTC),
		PartyGSTIN: partyGSTIN, POS: pos, Lines: []books.Line{
			{Ledger: "Party", IsParty: true, Amount: -(taxable + igst)},
			{Ledger: "Sales 18%", Category: "sales", Amount: taxable, RateBP: 1800},
			{Ledger: "Output IGST", Category: "gst_igst", Amount: igst},
		}}
}

func limit(money.Paise) func(time.Time) (money.Paise, bool) {
	return func(time.Time) (money.Paise, bool) { return 10000000, true } // Rs 1 lakh
}

func TestB2CLIsAboveTheLimitOnly(t *testing.T) {
	// Rs 1,00,000.00 exactly is B2CS; Rs 1,18,000.00 is B2CL.
	at := sale("A", "29", "", 8474576, 1525424)     // value 1,00,000.00
	above := sale("B", "29", "", 10000000, 1800000) // value 1,18,000.00
	f := Prepare("27AAACS1234Q1Z5", "2026-04", []books.Voucher{at, above}, limit(0))
	if p := f.Value("b2cl|taxable"); p == nil || *p != 10000000 {
		t.Errorf("B2CL taxable = %v, want invoice B only", p)
	}
	if p := f.Value("b2cs|taxable"); p == nil || *p != 8474576 {
		t.Errorf("B2CS taxable = %v, want invoice A only", p)
	}
	js, _ := json.Marshal(f.Output)
	if !strings.Contains(string(js), `"b2cl":[{"pos":"29","inv":[{"inum":"B"`) || !strings.Contains(string(js), `"sply_ty":"INTER"`) {
		t.Errorf("JSON = %s", js)
	}
}

func TestCreditNoteToRegisteredPartyIsCDNR(t *testing.T) {
	cn := sale("CN1", "27", "27AABCL1111A1ZG", 0, 0)
	cn.BaseType, cn.Type = "Credit Note", "Credit Note"
	cn.Lines = []books.Line{
		{Ledger: "Party", IsParty: true, Amount: 1180},
		{Ledger: "Sales 18%", Category: "sales", Amount: -1000, RateBP: 1800},
		{Ledger: "Output CGST", Category: "gst_cgst", Amount: -90},
		{Ledger: "Output SGST", Category: "gst_sgst", Amount: -90},
	}
	f := Prepare("27AAACS1234Q1Z5", "2026-04", []books.Voucher{cn}, limit(0))
	if p := f.Value("cdnr.credit|taxable"); p == nil || *p != 1000 {
		t.Errorf("credit notes taxable = %v", p)
	}
	js, _ := json.Marshal(f.Output)
	if !strings.Contains(string(js), `"ntty":"C"`) || !strings.Contains(string(js), `"val":11.80`) {
		t.Errorf("JSON = %s", js)
	}
}

func TestDocumentsThatCannotBePreparedAreListed(t *testing.T) {
	noPOS := sale("N", "", "", 1000, 180)
	noRate := sale("R", "27", "", 1000, 180)
	noRate.Lines[1].RateBP = 0
	unregNote := sale("U", "27", "", 0, 0)
	unregNote.BaseType = "Credit Note"
	f := Prepare("27AAACS1234Q1Z5", "2026-04", []books.Voucher{noPOS, noRate, unregNote, sale("OK", "27", "", 1000, 180)}, limit(0))
	if len(f.Notes) != 3 {
		t.Errorf("notes = %v", f.Notes)
	}
	if p := f.Value("b2cs|taxable"); p == nil || *p != 1000 {
		t.Errorf("B2CS = %v", p)
	}
	if f.Value("skipped|taxable") != nil {
		t.Error("the skipped documents' field must stay blank")
	}
}
