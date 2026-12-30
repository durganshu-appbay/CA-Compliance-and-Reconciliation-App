// Package itr reads a company's income-tax return, ITR-6, from the JSON file the e-filing
// portal's utility makes and accepts (schema ITR-6_2026_Main_V1.0, AY 2026-27, released on
// incometax.gov.in on 04-08-2026). Only the figures the app compares with the books are read.
//
// [ASSUMPTION] Later assessment years keep these elements; a return for another year is read
// the same way, its year taken from Form_ITR6.AssessmentYear.
package itr

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
)

var (
	// ErrNotITR is returned for a file that is not an ITR JSON.
	ErrNotITR = errors.New("itr: not an ITR JSON file")
	// ErrOtherForm is returned for an ITR JSON of another form, such as an LLP's ITR-5.
	ErrOtherForm = errors.New("itr: only the ITR-6 is read")
)

// Figures the app reads, by key. Amounts in the return are whole rupees.
const (
	RevenueFromOperations = "revenue_from_operations" // Trading account: revenue from operations
	Purchases             = "purchases"               // Trading account: purchases (net of refunds and duty)
	ProfitBeforeTax       = "profit_before_tax"       // Profit and loss account: profit before tax
	TotalAssets           = "total_assets"            // Balance sheet: total assets
)

// Return is what was read from an ITR-6.
type Return struct {
	AssessmentYear string // "2026-27"
	FY             string // the financial year it is for: "2025-26"
	PAN            string
	Rupees         map[string]int64 // only the figures the return has
}

var year = regexp.MustCompile(`^[0-9]{4}$`)

// Parse reads an ITR-6 JSON file.
func Parse(data []byte) (Return, error) {
	var f struct {
		ITR struct {
			ITR6 *struct {
				Form struct {
					FormName       string
					AssessmentYear string
				} `json:"Form_ITR6"`
				Gen struct {
					Org struct{ PAN string } `json:"OrgFirmInfo"`
				} `json:"PartA_GEN1"`
				Trading struct {
					TotRevenueFrmOperations *int64
					Purchases               *int64
				} `json:"TradingAccount"`
				PL struct {
					Debits struct {
						Acnt struct{ PBT *int64 } `json:"DebitPlAcnt"`
					} `json:"DebitsToPL"`
				} `json:"PARTA_PL"`
				BS struct{ TotalAssets *int64 } `json:"PARTA_BSFor6FrmAY13"`
			}
		}
	}
	if err := json.Unmarshal(data, &f); err != nil {
		return Return{}, fmt.Errorf("%w: %v", ErrNotITR, err)
	}
	r := f.ITR.ITR6
	if r == nil {
		var other struct{ ITR map[string]json.RawMessage }
		if json.Unmarshal(data, &other) == nil && len(other.ITR) > 0 {
			return Return{}, ErrOtherForm
		}
		return Return{}, fmt.Errorf("%w: it has no ITR form", ErrNotITR)
	}
	if r.Form.FormName != "ITR-6" {
		return Return{}, fmt.Errorf("%w: its form name is %q", ErrNotITR, r.Form.FormName)
	}
	if !year.MatchString(r.Form.AssessmentYear) {
		return Return{}, fmt.Errorf("%w: the assessment year %q is not a year", ErrNotITR, r.Form.AssessmentYear)
	}
	ay, _ := strconv.Atoi(r.Form.AssessmentYear)
	out := Return{
		AssessmentYear: fmt.Sprintf("%d-%02d", ay, (ay+1)%100),
		FY:             fmt.Sprintf("%d-%02d", ay-1, ay%100),
		PAN:            r.Gen.Org.PAN,
		Rupees:         map[string]int64{},
	}
	for key, v := range map[string]*int64{RevenueFromOperations: r.Trading.TotRevenueFrmOperations, Purchases: r.Trading.Purchases,
		ProfitBeforeTax: r.PL.Debits.Acnt.PBT, TotalAssets: r.BS.TotalAssets} {
		if v != nil {
			out.Rupees[key] = *v
		}
	}
	return out, nil
}
