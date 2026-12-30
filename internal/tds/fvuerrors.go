package tds

import (
	"regexp"
	"strings"
)

// FVUError is one line of FVU's error file (.err, separated by "^": line, record type, batch,
// challan, deductee, error code, FVU's description), with the app's plain words when it has them.
type FVUError struct {
	Line    string `json:"line"`
	Record  string `json:"record"`
	Code    string `json:"code"`
	Message string `json:"message"` // FVU's own words
	Plain   string `json:"plain"`   // what to do, in plain words; "" when the app has none
}

var fvuCodeRe = regexp.MustCompile(`^T-FV-[0-9]{4}$`)

// plainFVU explains FVU error codes in plain words. The codes and FVU's messages come from the
// FVU 1.2 program itself (no official list is published); these explanations are the app's.
// [ASSUMPTION] needs CA check.
var plainFVU = map[string]string{
	"T-FV-1010": "The TAN in the statement is not valid: check the company's TAN in its details.",
	"T-FV-1029": "The challan file (.csi) is not valid. Download it again from the e-filing portal for the TAN and upload it unchanged.",
	"T-FV-1030": "The challan file (.csi) was not found. Upload it on this tab.",
	"T-FV-1031": "The challan file (.csi) has no challans. Download it for the dates the TDS was paid.",
	"T-FV-1032": "The challan file (.csi) is damaged or was changed. Download it again and upload it unchanged.",
	"T-FV-1041": "A challan file (.csi) is needed for challans that paid tax. Upload it on this tab.",
	"T-FV-2027": "The TAN is not valid: check the company's TAN in its details.",
	"T-FV-2028": "The TAN is missing: enter it in the company's details.",
	"T-FV-2030": "The deductor's PAN is not valid: check the company's PAN.",
	"T-FV-3036": "A challan has no BSR code: enter it for the challan on this tab.",
	"T-FV-3040": "A challan date is not valid or is in the future: check the payment voucher's date in Tally.",
	"T-FV-3139": "A challan's BSR code is not a known bank branch: check it against the challan receipt.",
	"T-FV-3141": "A challan in the statement is not in the challan file (.csi): check its BSR code, date, serial number and amount against the receipt, or download a newer challan file that covers its date.",
	"T-FV-3149": "A BSR code must be 7 digits: check it against the challan receipt.",
	"T-FV-3175": "The challan file (.csi) or FVU is old. Download a new challan file, and use the latest FVU.",
	"T-FV-4266": "A deductee's PAN is not valid: check the PAN in the party's ledger in Tally; without a valid PAN the higher rate applies.",
	"T-FV-6069": "The challan file (.csi) is for another TAN. Download it for the company's TAN.",
	"T-FV-6308": "A deductee's PAN is not valid: check the PAN in the party's ledger in Tally.",
}

// parseFVUErrors reads FVU's .err file. A line that is not in the expected form is kept whole as
// the message.
func parseFVUErrors(text string) []FVUError {
	var out []FVUError
	for _, l := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		f := strings.Split(l, "^")
		e := FVUError{Message: l}
		for i, v := range f {
			if fvuCodeRe.MatchString(strings.TrimSpace(v)) {
				e.Code = strings.TrimSpace(v)
				e.Message = strings.TrimSpace(strings.Join(f[i+1:], " "))
				if i >= 2 {
					e.Line, e.Record = strings.TrimSpace(f[0]), strings.TrimSpace(f[1])
				}
				break
			}
		}
		e.Plain = plainFVU[e.Code]
		out = append(out, e)
	}
	return out
}

// HowToGetCSI says how to download the challan file (.csi), from the e-filing portal's FAQ.
const HowToGetCSI = "Download the challan file (.csi): log in to the e-filing portal (incometax.gov.in) with the TAN, " +
	"go to e-File > e-Pay Tax > Payment History, filter by the payment dates (at most 24 months) and download the CSI file. " +
	"For challans paid before 1 July 2022, use Protean's OLTAS Challan Status Inquiry (TAN based view). Upload it here unchanged."
