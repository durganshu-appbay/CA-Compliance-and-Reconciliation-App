package gstr3b

import (
	"testing"
	"time"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/books"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/forms"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/money"
)

func sale(pos, partyGSTIN, regType string, taxable, igst money.Paise) books.Voucher {
	return books.Voucher{BaseType: "Sales", Type: "Sales", Number: "1", Date: time.Date(2026, 4, 10, 0, 0, 0, 0, time.UTC),
		POS: pos, PartyGSTIN: partyGSTIN, PartyRegType: regType, Lines: []books.Line{
			{IsParty: true, Amount: -(taxable + igst)},
			{Category: "sales", Amount: taxable, RateBP: 1800},
			{Category: "gst_igst", Amount: igst},
		}}
}

func value(f forms.Form, key string) *money.Paise { return f.Value(key) }

func TestInterStateUnregisteredGoesTo32(t *testing.T) {
	f := Prepare("27AAACS1234Q1Z5", []books.Voucher{
		sale("29", "", "Unregistered/Consumer", 1000, 180),
		sale("29", "29AABCK1234L1Z2", "Regular", 5000, 900), // registered: not in 3.2
		sale("27", "", "Unregistered/Consumer", 700, 0),     // intra-State: no GST charged here, so unplaced
	}, nil)
	if p := value(f, "3.2|unregistered|taxable|29"); p == nil || *p != 1000 {
		t.Errorf("3.2 = %v", p)
	}
	if p := value(f, "3.1|a|taxable"); p == nil || *p != 6000 {
		t.Errorf("3.1(a) = %v", p)
	}
	// A voucher without GST cannot be placed: 3.1(b), (c), (e) stay blank.
	if value(f, "3.1|c|taxable") != nil || value(f, "3.1|b|taxable") != nil {
		t.Error("3.1(b) and (c) should be blank")
	}
}

func TestZeroRatedIsZeroOnlyWhenNothingIsUnplaced(t *testing.T) {
	f := Prepare("27AAACS1234Q1Z5", []books.Voucher{sale("29", "", "", 1000, 180)}, nil)
	if p := value(f, "3.1|b|taxable"); p == nil || *p != 0 {
		t.Errorf("3.1(b) = %v, want 0", p)
	}
	sez := Prepare("27AAACS1234Q1Z5", []books.Voucher{sale("29", "29AABCK1234L1Z2", "SEZ", 1000, 180)}, nil)
	if value(sez, "3.1|b|taxable") != nil {
		t.Error("a sale to an SEZ party leaves 3.1(b) blank")
	}
}

func TestPortalJSONRefusesBlanks(t *testing.T) {
	f := Prepare("27AAACS1234Q1Z5", nil, nil)
	if _, err := PortalJSON("27AAACS1234Q1Z5", "2026-04", f.Fields); err == nil {
		t.Error("blank fields must stop the file")
	}
}
