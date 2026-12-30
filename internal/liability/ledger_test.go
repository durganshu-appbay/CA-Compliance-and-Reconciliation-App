package liability

import (
	"testing"
	"time"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/money"
)

func d(s string) time.Time {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return t
}

var months = []string{"2026-04", "2026-05", "2026-06"}

func due20(m string) time.Time {
	t, _ := time.Parse("2006-01", m)
	return t.AddDate(0, 1, 19)
}

// The plan's example: Rs 100 due, Rs 80 paid leaves Rs 20 outstanding; Rs 120 is expected next month.
func TestShortfallCarriesForward(t *testing.T) {
	dues := []Movement{{Date: d("2026-04-30"), Amount: 10000}, {Date: d("2026-05-31"), Amount: 10000}}
	paid := []Movement{{Date: d("2026-05-15"), Amount: 8000}}
	got := Ledger(months, dues, paid, due20, DayRate(1800), d("2026-05-31"))
	apr, may := got[0], got[1]
	if apr.Paid != 8000 || apr.ShortfallAtDue != 2000 || apr.Closing != 2000 {
		t.Errorf("April = %+v", apr)
	}
	if may.Opening != 2000 || may.Expected != 12000 || may.Closing != 12000 {
		t.Errorf("May = %+v", may)
	}
	// Rs 20 unpaid from 20 May to 31 May: 11 days at 18% a year = 10.85 paise, rounded to 11.
	if apr.Interest != 11 {
		t.Errorf("April interest = %d paise, want 11", apr.Interest)
	}
}

func TestPaidOnTimeHasNoShortfallOrInterest(t *testing.T) {
	dues := []Movement{{Date: d("2026-04-30"), Amount: 10000}}
	paid := []Movement{{Date: d("2026-05-20"), Amount: 10000}} // on the due date
	got := Ledger(months, dues, paid, due20, DayRate(1800), d("2026-06-30"))
	if got[0].ShortfallAtDue != 0 || got[0].Interest != 0 || got[0].Closing != 0 {
		t.Errorf("April = %+v", got[0])
	}
}

func TestLatePaymentEarnsInterestUntilPaid(t *testing.T) {
	dues := []Movement{{Date: d("2026-04-30"), Amount: 3650000}} // Rs 36,500
	paid := []Movement{{Date: d("2026-05-30"), Amount: 3650000}} // 10 days late
	got := Ledger(months, dues, paid, due20, DayRate(1800), d("2026-06-30"))
	// 36,500 x 18% x 10 / 365 = Rs 180.00.
	if got[0].Interest != 18000 || got[0].ShortfallAtDue != 3650000 {
		t.Errorf("April = %+v", got[0])
	}
}

func TestCreditIsUsedAgainstLaterDues(t *testing.T) {
	dues := []Movement{{Date: d("2026-04-30"), Amount: -5000}, {Date: d("2026-05-31"), Amount: 3000}}
	got := Ledger(months, dues, nil, due20, DayRate(1800), d("2026-06-30"))
	if got[1].ShortfallAtDue != 0 || got[1].Closing != -2000 {
		t.Errorf("May = %+v", got[1])
	}
}

func TestTDSInterestCountsMonthsOrPart(t *testing.T) {
	i := MonthRate(150)
	// Deducted 2 April, due 7 May, paid 8 May: April and May, 2 months at 1.5% = 3% of Rs 1,000.
	if got := i(100000, d("2026-04-02"), d("2026-05-07"), d("2026-05-08")); got != 3000 {
		t.Errorf("late = %d", got)
	}
	if got := i(100000, d("2026-04-02"), d("2026-05-07"), d("2026-05-07")); got != 0 {
		t.Errorf("on time = %d", got)
	}
}

func TestSetOff(t *testing.T) {
	// The recorded test company's April: output IGST 1,800, CGST 3,275, SGST 3,275; input IGST
	// 5,400, CGST 720, SGST 720. IGST credit goes to what CGST and SGST credits cannot cover.
	cash, left := SetOff(Taxes{180000, 327500, 327500, 0}, Taxes{540000, 72000, 72000, 0})
	if cash != (Taxes{0, 0, 151000, 0}) || left != (Taxes{}) {
		t.Errorf("cash %v, left %v", cash, left)
	}
	// CGST credit never pays SGST.
	cash, left = SetOff(Taxes{0, 0, 1000, 0}, Taxes{0, 1000, 0, 0})
	if cash != (Taxes{0, 0, 1000, 0}) || left != (Taxes{0, 1000, 0, 0}) {
		t.Errorf("cash %v, left %v", cash, left)
	}
	// CGST credit pays IGST once CGST is paid.
	cash, left = SetOff(Taxes{500, 200, 0, 0}, Taxes{0, 1000, 0, 0})
	if cash != (Taxes{}) || left != (Taxes{0, 300, 0, 0}) {
		t.Errorf("cash %v, left %v", cash, left)
	}
	// Cess credit pays only cess.
	cash, _ = SetOff(Taxes{100, 0, 0, 0}, Taxes{0, 0, 0, 500})
	if cash != (Taxes{100, 0, 0, 0}) {
		t.Errorf("cash %v", cash)
	}
}

var _ = money.Paise(0)

func date(s string) time.Time {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return t
}

// A change of rate in the middle of a month: GST interest splits the days at the change; TDS
// interest takes each month or part at the rate in force on its first day.
func TestInterestWhenTheRateChangesMidMonth(t *testing.T) {
	change := date("2026-10-01")
	rate := func(before, after int64) Rate {
		return func(d time.Time) (int64, bool) {
			if d.Before(change) {
				return before, true
			}
			return after, true
		}
	}
	// Rs 1,000 due 20 September, paid 20 October: 10 days at 18% and 20 days at 24% a year:
	// 1,00,000 paise x (10 x 1800 + 20 x 2400) / (10000 x 365) = 1,808.2, so 1,808 paise.
	if got := DayRates(rate(1800, 2400))(100000, time.Time{}, date("2026-09-20"), date("2026-10-20")); got != 1808 {
		t.Errorf("GST interest: %d paise, want 1808", got)
	}
	// The same days at one rate.
	if got := DayRates(rate(1800, 1800))(100000, time.Time{}, date("2026-09-20"), date("2026-10-20")); got != DayRate(1800)(100000, time.Time{}, date("2026-09-20"), date("2026-10-20")) {
		t.Errorf("one rate: %d", got)
	}
	// Rs 1,000 deducted 15 September, due 7 October, paid 10 November: September at 1.5%, October
	// and November at 1%: 1,00,000 x 350 / 10000 = 3,500 paise.
	if got := MonthRates(rate(150, 100))(100000, date("2026-09-15"), date("2026-10-07"), date("2026-11-10")); got != 3500 {
		t.Errorf("TDS interest: %d paise, want 3500", got)
	}
	// A day without a rate entered earns nothing; it is not guessed.
	none := func(d time.Time) (int64, bool) { return 1800, d.Before(change) }
	if got := DayRates(none)(100000, time.Time{}, date("2026-09-20"), date("2026-10-20")); got != 493 {
		t.Errorf("GST interest with no rate from October: %d paise, want 493 (10 days)", got)
	}
}
