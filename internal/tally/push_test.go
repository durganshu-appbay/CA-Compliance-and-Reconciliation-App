package tally_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tally"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tally/tallytest"
)

func TestVoucherXMLWritesTheVoucherAsTallyReadsIt(t *testing.T) {
	v := tallytest.PushVoucher
	v.Narration = "Supplier's invoice <PSC/102> & GSTR-2B"
	x, err := tally.VoucherXML("Test Softworks Pvt Ltd", v)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"<TALLYREQUEST>Import Data</TALLYREQUEST>", "<SVCURRENTCOMPANY>Test Softworks Pvt Ltd</SVCURRENTCOMPANY>",
		`<VOUCHER VCHTYPE="Purchase" ACTION="Create"`, "<DATE>20260402</DATE>", "<REFERENCE>PSC/102</REFERENCE>",
		"<NARRATION>Supplier&#39;s invoice &lt;PSC/102&gt; &amp; GSTR-2B</NARRATION>",
		"<LEDGERNAME>Paper Supplies Co</LEDGERNAME>\n  <ISDEEMEDPOSITIVE>No</ISDEEMEDPOSITIVE>\n  <AMOUNT>1180.00</AMOUNT>",
		"<BILLTYPE>New Ref</BILLTYPE>",
		"<LEDGERNAME>Purchase 18%</LEDGERNAME>\n  <ISDEEMEDPOSITIVE>Yes</ISDEEMEDPOSITIVE>\n  <AMOUNT>-1000.00</AMOUNT>",
	} {
		if !strings.Contains(x, want) {
			t.Errorf("missing %q in\n%s", want, x)
		}
	}
	if strings.Contains(x, ",") {
		t.Error("amounts must not be grouped")
	}
	if name, ok := tally.RecordingName([]byte(x)); !ok || name != "ca-import.xml" {
		t.Errorf("recording name = %q", name)
	}
}

func TestVoucherXMLRefusesAnUnbalancedVoucher(t *testing.T) {
	v := tallytest.PushVoucher
	v.Lines = append([]tally.Line(nil), v.Lines...)
	v.Lines[0].Amount++
	if _, err := tally.VoucherXML("Test Softworks Pvt Ltd", v); !errors.Is(err, tally.ErrNotBalanced) {
		t.Errorf("unbalanced: %v", err)
	}
	v.Lines = v.Lines[:1]
	v.Lines[0].Amount = 0
	if _, err := tally.VoucherXML("Test Softworks Pvt Ltd", v); !errors.Is(err, tally.ErrNotBalanced) {
		t.Errorf("one line: %v", err)
	}
}

func TestImportReadsCreatedAndRefused(t *testing.T) {
	replies := map[string]string{
		"created": "<RESPONSE>\r\n <CREATED>1</CREATED>\r\n <LASTVCHID>28</LASTVCHID>\r\n <ERRORS>0</ERRORS>\r\n</RESPONSE>",
		// As TallyPrime 7.2 answered a delete of a voucher it did not have.
		"refused": "<RESPONSE>\r\n <LINEERROR>Voucher does not exist!</LINEERROR>\r\n <CREATED>0</CREATED>\r\n <ERRORS>1</ERRORS>\r\n</RESPONSE>",
	}
	for name, reply := range replies {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(reply)) }))
		res, err := tally.NewClient(srv.URL).Import(context.Background(), "<ENVELOPE/>")
		srv.Close()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		switch name {
		case "created":
			if res.Created != 1 || res.LastVoucherID != 28 || len(res.LineErrors) != 0 {
				t.Errorf("created = %+v", res)
			}
		case "refused":
			if res.Created != 0 || res.Errors != 1 || len(res.LineErrors) != 1 || res.LineErrors[0] != "Voucher does not exist!" {
				t.Errorf("refused = %+v", res)
			}
		}
	}
}
