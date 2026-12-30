package onboarding

import (
	"encoding/json"
	"fmt"
	"time"
)

// Due-date rule kinds (see migration 00007).
const (
	KindMonthAfter   = "month_after"
	KindAfterQuarter = "after_quarter"
	KindDates        = "dates"
	KindAfterAGM     = "after_agm"
	KindOngoing      = "ongoing"
)

// dueParams are a due-date rule's parameters. nil params mean the due date is not yet entered.
type dueParams struct {
	Day           int      `json:"day"`
	MarchDay      int      `json:"march_day"`
	Dates         []string `json:"dates"`
	Anchor        string   `json:"anchor"`
	Days          int      `json:"days"`
	StateDay      bool     `json:"state_day"`       // after_quarter: the day is per state (QRMP values)
	NotQuarterEnd bool     `json:"not_quarter_end"` // month_after: not for the last month of a quarter
}

// period is the stretch of time a return covers.
type period struct {
	start, end time.Time
	label      string
}

func date(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

// fyStart is the starting year of the financial year (April to March) containing d.
func fyStart(d time.Time) int {
	if d.Month() < time.April {
		return d.Year() - 1
	}
	return d.Year()
}

func fyLabel(y int) string { return fmt.Sprintf("FY %d-%02d", y, (y+1)%100) }

// periods lists the periods of a rule kind in the financial years starting in years fy-1 and fy,
// so that returns for last year that fall due this year are included.
func periods(kind string, p dueParams, fy int) ([]period, error) {
	var out []period
	for y := fy - 1; y <= fy; y++ {
		switch kind {
		case KindMonthAfter:
			for i := 0; i < 12; i++ {
				s := date(y, time.April, 1).AddDate(0, i, 0)
				out = append(out, period{s, s.AddDate(0, 1, -1), s.Format("Jan 2006")})
			}
		case KindAfterQuarter:
			out = append(out, split(y, 4)...)
		case KindDates:
			n := len(p.Dates)
			if n != 1 && n != 2 && n != 4 {
				return nil, fmt.Errorf("a dates rule needs 1, 2 or 4 dates, not %d", n)
			}
			out = append(out, split(y, n)...)
		case KindAfterAGM:
			out = append(out, split(y, 1)...)
		default:
			return nil, fmt.Errorf("kind %q has no periods", kind)
		}
	}
	return out, nil
}

// split divides the financial year starting in y into n equal periods of months.
func split(y, n int) []period {
	months := 12 / n
	var out []period
	for i := 0; i < n; i++ {
		s := date(y, time.April, 1).AddDate(0, i*months, 0)
		label := fyLabel(y)
		switch n {
		case 4:
			label = fmt.Sprintf("Q%d %d-%02d", i+1, y, (y+1)%100)
		case 2:
			label = fmt.Sprintf("H%d %d-%02d", i+1, y, (y+1)%100)
		}
		out = append(out, period{s, s.AddDate(0, months, -1), label})
	}
	return out
}

// dueDate computes the due date of one period. index is the period's place in its financial
// year (0-based), used by the dates kind. agm is the date of the AGM for the period's financial
// year, if known; after_agm returns false without it.
func dueDate(kind string, p dueParams, per period, index int, agm *time.Time) (time.Time, bool, error) {
	switch kind {
	case KindMonthAfter:
		day := p.Day
		if per.start.Month() == time.March && p.MarchDay != 0 {
			day = p.MarchDay
		}
		next := per.start.AddDate(0, 1, 0)
		return date(next.Year(), next.Month(), day), true, nil
	case KindAfterQuarter:
		next := per.end.AddDate(0, 0, 1)
		return date(next.Year(), next.Month(), p.Day), true, nil
	case KindDates:
		var m, d int
		if _, err := fmt.Sscanf(p.Dates[index], "%d-%d", &m, &d); err != nil {
			return time.Time{}, false, fmt.Errorf("date %q is not MM-DD", p.Dates[index])
		}
		from := per.start // first such date on or after the period starts
		if p.Anchor == "end" {
			from = per.end.AddDate(0, 0, 1) // first such date after the period ends
		}
		due := date(from.Year(), time.Month(m), d)
		if due.Before(from) {
			due = due.AddDate(1, 0, 0)
		}
		return due, true, nil
	case KindAfterAGM:
		if agm == nil {
			return time.Time{}, false, nil
		}
		return agm.AddDate(0, 0, p.Days), true, nil
	}
	return time.Time{}, false, fmt.Errorf("kind %q has no due date", kind)
}

func parseDueParams(raw []byte) (*dueParams, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var p dueParams
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	return &p, nil
}
