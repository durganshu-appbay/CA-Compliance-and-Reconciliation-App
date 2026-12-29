package recon

import (
	"testing"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/forms"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/money"
)

func TestNormNumber(t *testing.T) {
	for in, want := range map[string]string{
		"inv/0042": "INV42", "INV-42": "INV42", "DHL/055": "DHL55", "100": "100", "A-100/007": "A1007", "0": "0", " psc 101 ": "PSC101",
	} {
		if got := normNumber(in); got != want {
			t.Errorf("normNumber(%q) = %q, want %q", in, got, want)
		}
	}
}

func doc(gstin, number string, taxable, igst money.Paise) PurchaseDoc {
	return PurchaseDoc{SupplierGSTIN: gstin, Number: number, Amounts: [5]money.Paise{taxable, igst}}
}

func noSim([]string, []string) (map[[2]int]int, error) { return map[[2]int]int{}, nil }

func TestRejectedAndNotAvailableITC(t *testing.T) {
	books := []PurchaseDoc{doc("07AABCD3333C1ZA", "A1", 1000, 180), doc("07AABCD3333C1ZA", "A2", 2000, 360)}
	rejected := doc("07AABCD3333C1ZA", "A1", 1000, 180)
	rejected.Rejected = true
	unavailable := doc("07AABCD3333C1ZA", "A2", 2000, 360)
	unavailable.ITCAvailable, unavailable.ITCReason = "N", "P"
	got, err := ComparePurchases(books, nil, []PurchaseDoc{rejected, unavailable}, noSim)
	if err != nil {
		t.Fatal(err)
	}
	count := map[string]int{}
	for _, f := range got {
		count[f.Kind]++
	}
	// Both are matched (no "not in" finding); the ITC the books take exceeds what is available.
	if count[KindITCRejected] != 1 || count[KindITCNotAvailable] != 1 || count[KindITCNotIn2B] != 0 || count[KindITCTotalDiffers] != 1 {
		t.Errorf("findings = %+v", got)
	}
}

func TestProbableMatchNeedsTheSameAmounts(t *testing.T) {
	sim := func([]string, []string) (map[[2]int]int, error) { return map[[2]int]int{{1, 1}: 80}, nil }
	same, err := ComparePurchases([]PurchaseDoc{doc("07AABCD3333C1ZA", "X1", 1000, 180)}, nil,
		[]PurchaseDoc{doc("07AABCD3333C1ZA", "X1A", 1000, 180)}, sim)
	if err != nil || len(same) != 1 || same[0].Kind != KindITCProbable {
		t.Errorf("same amounts: %+v %v", same, err)
	}
	other, _ := ComparePurchases([]PurchaseDoc{doc("07AABCD3333C1ZA", "X1", 1000, 180)}, nil,
		[]PurchaseDoc{doc("07AABCD3333C1ZA", "X1A", 1000, 190)}, sim)
	for _, f := range other {
		if f.Kind == KindITCProbable {
			t.Errorf("different amounts must not pair: %+v", other)
		}
	}
}

func TestITCFromAnUnregisteredSupplier(t *testing.T) {
	got, _ := ComparePurchases(nil, []PurchaseDoc{doc("", "U1", 1000, 180)}, nil, noSim)
	if len(got) != 2 || got[0].Kind != KindITCUnregistered {
		t.Errorf("findings = %+v", got)
	}
}

func TestCompareGSTR3BMapsPlacesAndNotesBlanks(t *testing.T) {
	p := func(key string, v *money.Paise) forms.Field { return forms.Field{Key: key, Label: key, Paise: v} }
	prepared := []forms.Field{
		p("3.1|a|igst", forms.P(100)), p("3.2|unregistered|taxable|29", forms.P(500)), p("4|B1|igst", nil), p("5|non_gst|inter", forms.P(7)),
	}
	filed := []FiledCell{
		{Table: "3.1", Row: "a", Column: "igst", Paise: forms.P(100)},
		{Table: "3.2", Row: "unregistered", Column: "taxable", Place: "29-Karnataka", Paise: forms.P(400)},
		{Table: "4", Row: "B1", Column: "igst", Paise: forms.P(0)},
	}
	got := CompareGSTR3B(prepared, filed)
	count := map[string]int{}
	for _, f := range got {
		count[f.Kind]++
	}
	if count[KindReturnDiffers] != 1 || count[KindNote] != 1 || count[KindReturnNotFiled] != 1 {
		t.Errorf("findings = %+v", got)
	}
}

func TestComparePreparedSkipsHandEntries(t *testing.T) {
	stored := []forms.Field{{Key: "a|taxable", Paise: forms.P(100)}, {Key: "b|taxable", Paise: forms.P(5)}}
	now := forms.Form{Fields: []forms.Field{{Key: "a|taxable", Paise: forms.P(100)}, {Key: "b|taxable"}}}
	if got := ComparePrepared(stored, map[string]bool{"b|taxable": true}, now); len(got) != 0 {
		t.Errorf("findings = %+v", got)
	}
	now.Fields[0].Paise = forms.P(120)
	if got := ComparePrepared(stored, map[string]bool{"b|taxable": true}, now); len(got) != 1 || got[0].Kind != KindPreparedDiffers {
		t.Errorf("findings = %+v", got)
	}
}
