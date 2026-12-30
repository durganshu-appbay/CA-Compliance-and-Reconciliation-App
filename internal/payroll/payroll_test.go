package payroll

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

// The rates of the migration (from memory, needs CA check).
var rates = Rates{EPFEmployeeBP: 1200, EPSBP: 833, ESIEmployeeBP: 75, ESIEmployerBP: 325, Ceiling: []CeilingPart{{Days: 30, Ceiling: 1500000}}, MonthDays: 30, ESILimit: 2100000}

func load(t *testing.T) []Employee {
	t.Helper()
	data, err := os.ReadFile("testdata/salary-register-202604.csv")
	if err != nil {
		t.Fatal(err)
	}
	emps, err := Read(data)
	if err != nil {
		t.Fatal(err)
	}
	return emps
}

// The ECR of the invented register, worked out by hand:
//   - Asha: EPF and EPS wages 15,000; 12% = 1,800; 8.33% = 1,249.50, rounded to 1,250; difference 550;
//   - Ravi: EPF on actual 25,000 (3,000); EPS and EDLI capped at 15,000 (1,250); difference 1,750;
//   - Meena: not an EPS member; wages 12,500.50 round to 12,501; 12% = 1,500.12, so 1,500;
//   - Kiran has no UAN, so is not in the ECR.
func TestECRMatchesTheHandPreparedFile(t *testing.T) {
	r := Prepare(load(t), rates)
	want := "100000000001#~#Asha Test#~#18000#~#15000#~#15000#~#15000#~#1800#~#1250#~#550#~#0#~#0\r\n" +
		"100000000002#~#Ravi Example#~#32000#~#25000#~#15000#~#15000#~#3000#~#1250#~#1750#~#2#~#0\r\n" +
		"100000000003#~#Meena Sample#~#12501#~#12501#~#0#~#12501#~#1500#~#0#~#1500#~#0#~#0\r\n"
	if got := ECRText(r.ECR); got != want {
		t.Errorf("ECR =\n%s\nwant\n%s", got, want)
	}
	if len(r.Problems) != 1 || !strings.Contains(r.Problems[0], "Kiran Demo") {
		t.Errorf("problems = %v", r.Problems)
	}
}

// ESIC: wages up to Rs 21,000 with an IP number; contributions rounded up to the rupee.
func TestESIC(t *testing.T) {
	r := Prepare(load(t), rates)
	if len(r.ESIC) != 3 {
		t.Fatalf("ESIC = %+v", r.ESIC)
	}
	meena, kiran := r.ESIC[1], r.ESIC[2]
	if meena.Employee != 9400 || meena.Employer != 40700 || meena.Wages != 1250050 {
		t.Errorf("Meena = %+v", meena)
	}
	if kiran.Days != 15 || kiran.LastWorkingDay != "15/04/2026" || kiran.Reason != "2" || kiran.Employee != 6800 {
		t.Errorf("Kiran = %+v", kiran)
	}
	// Above the limit, an employee with an IP number is left out and listed.
	emps := load(t)
	emps[0].Gross = 2100100
	if r := Prepare(emps, rates); len(r.ESIC) != 2 || len(r.Problems) != 2 {
		t.Errorf("above the limit: %+v", r)
	}
	book, err := ESICWorkbook(r.ESIC)
	if err != nil {
		t.Fatal(err)
	}
	f, err := excelize.OpenReader(bytes.NewReader(book))
	if err != nil {
		t.Fatal(err)
	}
	rows, _ := f.GetRows("Sheet1")
	if len(rows) != 4 || rows[0][0] != "IP Number" || rows[2][3] != "12500.50" {
		t.Errorf("workbook rows = %v", rows)
	}
}

func TestReadRefuses(t *testing.T) {
	good, _ := os.ReadFile("testdata/salary-register-202604.csv")
	for name, c := range map[string]struct{ file, want string }{
		"another header":  {"code,name\r\nE1,A\r\n", "header row"},
		"bad UAN":         {strings.Replace(string(good), "100000000001", "12345", 1), "not 12 digits"},
		"EPF above gross": {strings.Replace(string(good), "18000.00,15000.00", "18000.00,19000.00", 1), "more than gross"},
		"bad amount":      {strings.Replace(string(good), "18000.00", "18000.001", 1), "not an amount"},
		"bad EPS flag":    {strings.Replace(string(good), ",0,Y,,\r\n", ",0,yes,,\r\n", 1), "Y or N"},
		"no employees":    {strings.SplitAfter(string(good), "\r\n")[0], "no employees"},
	} {
		if _, err := Read([]byte(c.file)); !errors.Is(err, ErrNotRegister) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

// The EPF wage ceiling rose from Rs 15,000 to Rs 25,000 on 17-09-2026 (S.O. 5109(E)). EPFO's FAQ
// works out September 2026 day by day: wages of 20,000 count 15,000 x 16/30 + 20,000 x 14/30 =
// 17,333.33, rounded to 17,333.
func TestCeilingChangeInTheMiddleOfTheMonth(t *testing.T) {
	emp := []Employee{{Code: "E1", Name: "Test Member", UAN: "100000000009", Gross: 2000000, EPFWages: 2000000, EPSMember: true}}
	sept := rates
	sept.Ceiling, sept.MonthDays = []CeilingPart{{Days: 16, Ceiling: 1500000}, {Days: 14, Ceiling: 2500000}}, 30
	upTo, full := true, false
	for _, c := range []struct {
		name               string
		r                  Rates
		onCeiling          *bool
		epf, eps, ee, pens int64
	}{
		{"August, up to the ceiling", rates, &upTo, 15000, 15000, 1800, 1250},
		{"September, up to the ceiling", sept, &upTo, 17333, 17333, 2080, 1444},
		{"September, full wages", sept, &full, 20000, 17333, 2400, 1444},
		{"September, not answered", sept, nil, 20000, 17333, 2400, 1444},
	} {
		c.r.PFOnCeiling = c.onCeiling
		l := Prepare(emp, c.r).ECR[0]
		if l.EPFWages != c.epf || l.EPSWages != c.eps || l.EDLIWages != c.eps || l.EEShare != c.ee || l.EPSShare != c.pens || l.ERShare != c.ee-c.pens {
			t.Errorf("%s: got %+v, want EPF %d, EPS and EDLI %d, shares %d / %d", c.name, l, c.epf, c.eps, c.ee, c.pens)
		}
	}
}

// EPFO's ECR 2.0 rules: no wages means NCP days equal to the days of the month.
func TestNoWagesNeedAllDaysAsNCP(t *testing.T) {
	r := rates
	emp := []Employee{{Code: "E2", Name: "On Leave Test", UAN: "100000000010", NCPDays: 12}}
	got := Prepare(emp, r)
	if len(got.Problems) != 1 || !strings.Contains(got.Problems[0], "NCP days must be the days of the month (30)") {
		t.Errorf("problems: %q", got.Problems)
	}
	emp[0].NCPDays = 30
	if got := Prepare(emp, r); len(got.Problems) != 0 {
		t.Errorf("all days NCP: %q", got.Problems)
	}
}
