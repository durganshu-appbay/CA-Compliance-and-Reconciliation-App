// Package liability keeps the liability ledger (plan 2.6 step 4): for each tax and month, what
// was due (from the books), what was paid, what is outstanding and carried forward, and the
// interest on what was paid late. A shortfall carries forward: Rs 100 due and Rs 80 paid leaves
// Rs 20 outstanding, so Rs 120 is expected the next month when Rs 100 falls due again.
//
// Code calculates everything, in whole paise. [ASSUMPTION] needs CA check: payments settle the
// oldest outstanding amount first; GST interest is the rate a year for each day late; TDS
// interest is the rate a month for each month or part of a month from the month of deduction to
// the month of payment.
package liability

import (
	"sort"
	"time"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/money"
)

// Movement is an amount due or paid on a date, with where it came from.
type Movement struct {
	Date      time.Time
	Amount    money.Paise
	Source    string
	VoucherID int64
}

// Month is one month of one head of the ledger. Paid is what was paid towards the month's
// due, whenever it was paid; Opening is what earlier months still owe.
type Month struct {
	Month          string      `json:"month"` // "YYYY-MM"
	Opening        money.Paise `json:"openingPaise"`
	Due            money.Paise `json:"duePaise"`
	Paid           money.Paise `json:"paidPaise"`
	Closing        money.Paise `json:"closingPaise"`
	DueDate        time.Time   `json:"dueDate"`
	ShortfallAtDue money.Paise `json:"shortfallPaise"` // the month's due still unpaid on its due date
	Interest       money.Paise `json:"interestPaise"`  // on the month's due paid late, or unpaid, to the as-of date
	Expected       money.Paise `json:"expectedPaise"`  // what the month's return should pay: this month's due plus what is carried in
}

// Interest works out interest on an amount from its due date to the date it was paid.
// deducted is when the amount arose (the TDS deduction date).
type Interest func(amount money.Paise, deducted, due, paid time.Time) money.Paise

// item is an amount due, partly settled.
type item struct {
	month    int
	deducted time.Time
	left     money.Paise
}

// Ledger builds a head's months from its dues and payments. Months are "YYYY-MM" in order;
// dueDate gives each month's due date; asOf is when unpaid amounts stop earning interest.
// A negative due (more credit than tax) is carried as a credit against later dues.
func Ledger(months []string, dues, payments []Movement, dueDate func(string) time.Time, interest Interest, asOf time.Time) []Month {
	out := make([]Month, len(months))
	index := map[string]int{}
	for i, m := range months {
		out[i] = Month{Month: m, DueDate: dueDate(m)}
		index[m] = i
	}
	monthOf := func(t time.Time) (int, bool) {
		i, ok := index[t.Format("2006-01")]
		return i, ok
	}

	// Events in date order: dues arise on their dates, payments settle the oldest dues first.
	type event struct {
		date time.Time
		due  bool
		m    Movement
	}
	var events []event
	for _, d := range dues {
		events = append(events, event{d.Date, true, d})
	}
	for _, p := range payments {
		events = append(events, event{p.Date, false, p})
	}
	sort.SliceStable(events, func(i, j int) bool {
		if !events[i].date.Equal(events[j].date) {
			return events[i].date.Before(events[j].date)
		}
		return events[i].due && !events[j].due // a due on the day of a payment comes first
	})

	var open []*item
	var credit money.Paise // credit carried (a negative due, or an overpayment)
	settle := func(amount money.Paise, paid time.Time) {
		for amount > 0 && len(open) > 0 {
			it := open[0]
			n := min(amount, it.left)
			it.left -= n
			amount -= n
			m := &out[it.month]
			m.Paid += n
			if paid.After(m.DueDate) {
				m.Interest += interest(n, it.deducted, m.DueDate, paid)
			}
			if it.left == 0 {
				open = open[1:]
			}
		}
		credit += amount
		if i, ok := monthOf(paid); ok && amount > 0 {
			out[i].Paid += amount // an advance: paid before anything was due
		}
	}
	paidByDue := map[int]money.Paise{} // what of a month's due was settled by its due date
	for _, e := range events {
		i, ok := monthOf(e.date)
		if !ok && e.due {
			continue
		}
		if e.due {
			out[i].Due += e.m.Amount
			if e.m.Amount < 0 {
				credit -= e.m.Amount
				continue
			}
			amt := e.m.Amount
			if credit > 0 { // earlier credit covers it at once
				n := min(credit, amt)
				credit -= n
				amt -= n
				paidByDue[i] += n
			}
			if amt > 0 {
				open = append(open, &item{month: i, deducted: e.date, left: amt})
			}
			continue
		}
		before := map[int]money.Paise{}
		for _, it := range open {
			before[it.month] += it.left
		}
		settle(e.m.Amount, e.date)
		after := map[int]money.Paise{}
		for _, it := range open {
			after[it.month] += it.left
		}
		for m, b := range before {
			if !e.date.After(out[m].DueDate) {
				paidByDue[m] += b - after[m]
			}
		}
	}
	// Interest on what is still unpaid, to the as-of date.
	for _, it := range open {
		m := &out[it.month]
		if asOf.After(m.DueDate) {
			m.Interest += interest(it.left, it.deducted, m.DueDate, asOf)
		}
	}
	var carried money.Paise
	for i := range out {
		m := &out[i]
		m.Opening = carried
		m.Closing = m.Opening + m.Due - m.Paid
		m.Expected = max(0, m.Opening+m.Due)
		if s := max(0, m.Due) - paidByDue[i]; s > 0 {
			m.ShortfallAtDue = s
		}
		carried = m.Closing
	}
	return out
}

// Rate is the interest rate in force on a date, in basis points; ok is false when not entered.
type Rate func(d time.Time) (bp int64, ok bool)

// DayRate is GST-style interest: bp a year for each day from the due date to the payment date,
// rounded to the nearest paisa.
func DayRate(bpPerYear int64) Interest {
	return DayRates(func(time.Time) (int64, bool) { return bpPerYear, true })
}

// DayRates is DayRate with the rate in force on each day late, so a change of rate in the middle
// of a month splits the days. A day with no rate entered earns nothing.
func DayRates(rate Rate) Interest {
	return func(amount money.Paise, _, due, paid time.Time) money.Paise {
		var bpDays int64
		for d := due.AddDate(0, 0, 1); !d.After(paid); d = d.AddDate(0, 0, 1) {
			if bp, ok := rate(d); ok {
				bpDays += bp
			}
		}
		if bpDays <= 0 {
			return 0
		}
		return roundDiv(int64(amount)*bpDays, 10000*365)
	}
}

// MonthRate is TDS-style interest: bp a month for each calendar month or part of one from the
// month of deduction to the month of payment, when paid after the due date.
func MonthRate(bpPerMonth int64) Interest {
	return MonthRates(func(time.Time) (int64, bool) { return bpPerMonth, true })
}

// MonthRates is MonthRate with each month or part at the rate in force on its first day (the
// deduction date for the first month). [ASSUMPTION] needs CA check.
func MonthRates(rate Rate) Interest {
	return func(amount money.Paise, deducted, due, paid time.Time) money.Paise {
		if !paid.After(due) {
			return 0
		}
		var bpMonths int64
		start := deducted
		for !start.After(paid) {
			if bp, ok := rate(start); ok {
				bpMonths += bp
			}
			start = time.Date(start.Year(), start.Month()+1, 1, 0, 0, 0, 0, start.Location())
		}
		return roundDiv(int64(amount)*bpMonths, 10000)
	}
}

// roundDiv divides positive n by d, rounding half up.
func roundDiv(n, d int64) money.Paise {
	return money.Paise((n + d/2) / d)
}
