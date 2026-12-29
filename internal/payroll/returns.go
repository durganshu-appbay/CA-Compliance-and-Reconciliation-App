package payroll

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/money"
)

// Rates are the month's payroll rates and ceilings (data, needs CA check).
type Rates struct {
	EPFEmployeeBP, EPSBP, ESIEmployeeBP, ESIEmployerBP int64
	EPSCeiling, ESILimit                               money.Paise
}

// ECRLine is one member's line of the EPF ECR. Amounts are whole rupees.
type ECRLine struct {
	UAN       string `json:"uan"`
	Name      string `json:"name"`
	Gross     int64  `json:"gross"`
	EPFWages  int64  `json:"epfWages"`
	EPSWages  int64  `json:"epsWages"`
	EDLIWages int64  `json:"edliWages"`
	EEShare   int64  `json:"eeShare"`
	EPSShare  int64  `json:"epsShare"`
	ERShare   int64  `json:"erShare"`
	NCPDays   int64  `json:"ncpDays"`
	Refunds   int64  `json:"refunds"`
}

// ESICLine is one insured person's line of the ESIC monthly contribution file, with the
// contributions worked out for the screen (the portal works them out itself).
type ESICLine struct {
	IP             string      `json:"ip"`
	Name           string      `json:"name"`
	Reason         string      `json:"reason"`
	LastWorkingDay string      `json:"lastWorkingDay"`
	Days           int         `json:"days"`
	Wages          money.Paise `json:"wagesPaise"`
	Employee       money.Paise `json:"employeePaise"`
	Employer       money.Paise `json:"employerPaise"`
}

// Returns is a month's payroll returns.
type Returns struct {
	ECR      []ECRLine  `json:"ecr"`
	ESIC     []ESICLine `json:"esic"`
	Problems []string   `json:"problems"` // employees left out, and why
}

// Prepare works out the ECR and ESIC lines. [ASSUMPTION] needs CA check:
//   - ECR (EPFO ECR 2.0, eleven fields): wages in whole rupees, rounded half up; EPS and EDLI wages
//     are EPF wages up to the ceiling (EPS only for EPS members); employee share = EPF wages x
//     rate; EPS share = EPS wages x rate; employer difference = employee share - EPS share; all
//     rounded half up to the rupee; refund of advances 0;
//   - ESIC: employees with an IP number and wages up to the limit; contributions rounded up to the
//     next rupee.
//
// An employee without a UAN is left out of the ECR, and one with an IP number but wages above the
// limit out of ESIC; both are listed.
func Prepare(emps []Employee, r Rates) Returns {
	var out Returns
	for _, e := range emps {
		if e.UAN == "" {
			if e.EPFWages > 0 {
				out.Problems = append(out.Problems, fmt.Sprintf("%s has EPF wages but no UAN, so is not in the ECR.", e.Name))
			}
		} else {
			epf := wholeRupees(e.EPFWages)
			ceiling := wholeRupees(r.EPSCeiling)
			edli := min(epf, ceiling)
			eps := int64(0)
			if e.EPSMember {
				eps = edli
			}
			ee := roundShare(epf, r.EPFEmployeeBP)
			pension := roundShare(eps, r.EPSBP)
			out.ECR = append(out.ECR, ECRLine{UAN: e.UAN, Name: e.Name, Gross: wholeRupees(e.Gross), EPFWages: epf,
				EPSWages: eps, EDLIWages: edli, EEShare: ee, EPSShare: pension, ERShare: ee - pension, NCPDays: int64(e.NCPDays)})
		}
		if e.ESICIP == "" {
			continue
		}
		if e.Gross > r.ESILimit {
			out.Problems = append(out.Problems, fmt.Sprintf("%s has wages of %s, above the ESI limit of %s, so is not in the ESIC file.", e.Name, e.Gross, r.ESILimit))
			continue
		}
		l := ESICLine{IP: e.ESICIP, Name: e.Name, Days: e.DaysPaid, Wages: e.Gross, Reason: e.ESICReason,
			Employee: ceilRupee(e.Gross, r.ESIEmployeeBP), Employer: ceilRupee(e.Gross, r.ESIEmployerBP)}
		if e.LastWorkingDay != nil {
			l.LastWorkingDay = e.LastWorkingDay.Format("02/01/2006")
		}
		out.ESIC = append(out.ESIC, l)
	}
	if out.Problems == nil {
		out.Problems = []string{}
	}
	return out
}

// ECRText is the ECR upload file: one line per member, eleven fields separated by "#~#", no header.
func ECRText(lines []ECRLine) string {
	var b strings.Builder
	for _, l := range lines {
		fields := []string{l.UAN, strings.ReplaceAll(l.Name, "#~#", " "), i(l.Gross), i(l.EPFWages), i(l.EPSWages), i(l.EDLIWages),
			i(l.EEShare), i(l.EPSShare), i(l.ERShare), i(l.NCPDays), i(l.Refunds)}
		b.WriteString(strings.Join(fields, "#~#"))
		b.WriteString("\r\n")
	}
	return b.String()
}

// ESICWorkbook is the ESIC monthly contribution file, with the columns of ESIC's template. Every
// cell is text, as the portal asks. [ASSUMPTION] the portal takes Excel 97-2003 (.xls): open this
// .xlsx and save it as .xls before uploading.
func ESICWorkbook(lines []ESICLine) ([]byte, error) {
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()
	sheet := "Sheet1"
	header := []string{"IP Number", "IP Name", "No of Days for which wages paid/payable during the month",
		"Total Monthly Wages", "Reason Code for Zero workings days", "Last Working Day"}
	text, err := f.NewStyle(&excelize.Style{NumFmt: 49})
	if err != nil {
		return nil, err
	}
	if err := f.SetColStyle(sheet, "A:F", text); err != nil {
		return nil, err
	}
	for c, h := range header {
		cell, _ := excelize.CoordinatesToCellName(c+1, 1)
		if err := f.SetCellStr(sheet, cell, h); err != nil {
			return nil, err
		}
	}
	for r, l := range lines {
		row := []string{l.IP, l.Name, strconv.Itoa(l.Days), rupeesText(l.Wages), l.Reason, l.LastWorkingDay}
		for c, v := range row {
			cell, _ := excelize.CoordinatesToCellName(c+1, r+2)
			if err := f.SetCellStr(sheet, cell, v); err != nil {
				return nil, err
			}
		}
	}
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// wholeRupees rounds paise to whole rupees, half up.
func wholeRupees(p money.Paise) int64 { return (int64(p) + 50) / 100 }

// roundShare is rupees x bp, rounded half up to the rupee.
func roundShare(rupees, bp int64) int64 { return (rupees*bp + 5000) / 10000 }

// ceilRupee is paise x bp, rounded up to the next rupee, in paise.
func ceilRupee(p money.Paise, bp int64) money.Paise {
	v := int64(p) * bp // paise x 10000
	r := (v + 1000000 - 1) / 1000000
	return money.Paise(r * 100)
}

func rupeesText(p money.Paise) string {
	return fmt.Sprintf("%d.%02d", int64(p)/100, int64(p)%100)
}

func i(n int64) string { return strconv.FormatInt(n, 10) }
