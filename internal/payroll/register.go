// Package payroll reads the salary register (this app's CSV template, docs/payroll.md) and
// prepares the month's EPF ECR and ESIC contribution file from it (plan 2.3).
package payroll

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/money"
)

// ErrNotRegister is wrapped by every error about the file's content.
var ErrNotRegister = errors.New("payroll: not a salary register in the template")

// Columns of the template, in order.
var Columns = []string{"employee_code", "name", "uan", "esic_ip", "gross_wages", "epf_wages", "days_paid", "ncp_days",
	"eps_member", "last_working_day", "esic_reason"}

// Employee is one row of the register. Amounts are paise.
type Employee struct {
	Code, Name, UAN, ESICIP string
	Gross, EPFWages         money.Paise
	DaysPaid, NCPDays       int
	EPSMember               bool
	LastWorkingDay          *time.Time
	ESICReason              string
}

var (
	uanRe = regexp.MustCompile(`^[0-9]{12}$`)
	ipRe  = regexp.MustCompile(`^[0-9]{10}$`)
)

// Read reads a salary register CSV. Each problem names its row; nothing is guessed.
func Read(data []byte) ([]Employee, error) {
	r := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))))
	r.TrimLeadingSpace = true
	header, err := r.Read()
	if err != nil {
		return nil, fmt.Errorf("%w: it has no header row", ErrNotRegister)
	}
	for i := range header {
		header[i] = strings.ToLower(strings.TrimSpace(header[i]))
	}
	if strings.Join(header, ",") != strings.Join(Columns, ",") {
		return nil, fmt.Errorf("%w: the header row must be %s", ErrNotRegister, strings.Join(Columns, ","))
	}
	var out []Employee
	for row := 2; ; row++ {
		f, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("%w: row %d: %v", ErrNotRegister, row, err)
		}
		if strings.Join(f, "") == "" {
			continue
		}
		e, err := employee(f)
		if err != nil {
			return nil, fmt.Errorf("%w: row %d: %v", ErrNotRegister, row, err)
		}
		out = append(out, e)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%w: it has no employees", ErrNotRegister)
	}
	return out, nil
}

func employee(f []string) (Employee, error) {
	for i := range f {
		f[i] = strings.TrimSpace(f[i])
	}
	e := Employee{Code: f[0], Name: f[1], UAN: f[2], ESICIP: f[3], ESICReason: f[10]}
	if e.Name == "" {
		return Employee{}, errors.New("the name is empty")
	}
	if e.UAN != "" && !uanRe.MatchString(e.UAN) {
		return Employee{}, fmt.Errorf("the UAN %q is not 12 digits", e.UAN)
	}
	if e.ESICIP != "" && !ipRe.MatchString(e.ESICIP) {
		return Employee{}, fmt.Errorf("the ESIC IP number %q is not 10 digits", e.ESICIP)
	}
	var err error
	if e.Gross, err = rupees(f[4], "gross wages"); err != nil {
		return Employee{}, err
	}
	if e.EPFWages, err = rupees(f[5], "EPF wages"); err != nil {
		return Employee{}, err
	}
	if e.EPFWages > e.Gross {
		return Employee{}, errors.New("EPF wages are more than gross wages")
	}
	if e.DaysPaid, err = days(f[6], "days paid"); err != nil {
		return Employee{}, err
	}
	if e.NCPDays, err = days(f[7], "NCP days"); err != nil {
		return Employee{}, err
	}
	switch strings.ToUpper(f[8]) {
	case "Y":
		e.EPSMember = true
	case "N":
	default:
		return Employee{}, errors.New("eps_member must be Y or N")
	}
	if f[9] != "" {
		d, err := time.Parse("02-01-2006", f[9])
		if err != nil {
			return Employee{}, fmt.Errorf("the last working day %q is not DD-MM-YYYY", f[9])
		}
		e.LastWorkingDay = &d
	}
	return e, nil
}

func rupees(s, what string) (money.Paise, error) {
	p, err := money.Parse(s)
	if err != nil || p < 0 {
		return 0, fmt.Errorf("%s %q is not an amount", what, s)
	}
	return p, nil
}

func days(s, what string) (int, error) {
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 || n > 31 {
		return 0, fmt.Errorf("%s %q is not a whole number of days", what, s)
	}
	return n, nil
}
