package compliance

import (
	"testing"
	"time"
)

func day(s string) time.Time {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return t
}

func ptr[T any](v T) *T { return &v }

// version makes a version; from and to are "" for open ends.
func version(id int64, firm bool, amount int64, from, to string) Version {
	v := Version{ID: id, Item: "x", FirmOwn: firm, Amount: ptr(amount), Status: NeedsCACheck}
	if from != "" {
		v.From = ptr(day(from))
	}
	if to != "" {
		v.To = ptr(day(to))
	}
	return v
}

func setOf(vs ...Version) *Set { return &Set{items: map[string][]Version{"x": vs}} }

func TestTheVersionInForceOnEachSideOfAChange(t *testing.T) {
	s := setOf(version(1, false, 1500000, "", ""), version(2, false, 2500000, "2026-09-17", ""))
	for _, c := range []struct {
		on   string
		want int64
	}{{"2026-09-16", 1500000}, {"2026-09-17", 2500000}, {"2020-01-01", 1500000}} {
		if got, _, ok := s.Amount("x", day(c.on)); !ok || got != c.want {
			t.Errorf("on %s: %d (%v), want %d", c.on, got, ok, c.want)
		}
	}
}

func TestAFirmsOwnValueAndTheShippedOne(t *testing.T) {
	// The firm's own value from 1 April beats the shipped one with no start; a later shipped
	// version (a new notification) beats the firm's older one; on the same start the firm wins.
	s := setOf(version(1, false, 100, "", ""), version(5, true, 200, "2026-04-01", ""),
		version(6, false, 300, "2027-04-01", ""), version(3, false, 400, "2028-04-01", ""), version(4, true, 500, "2028-04-01", ""))
	for _, c := range []struct {
		on   string
		want int64
	}{{"2026-03-31", 100}, {"2026-04-01", 200}, {"2027-04-01", 300}, {"2028-04-01", 500}} {
		if got, _, _ := s.Amount("x", day(c.on)); got != c.want {
			t.Errorf("on %s: %d, want %d", c.on, got, c.want)
		}
	}
}

func TestACorrectionReplacesTheSameStart(t *testing.T) {
	s := setOf(version(1, true, 100, "2026-04-01", ""), version(2, true, 150, "2026-04-01", ""))
	if got, v, _ := s.Amount("x", day("2026-05-01")); got != 150 || v.ID != 2 {
		t.Errorf("got %d from version %d, want the newer 150", got, v.ID)
	}
}

func TestNothingInForceIsNotEntered(t *testing.T) {
	s := setOf(version(1, false, 100, "2026-04-01", "2026-06-30"), Version{ID: 2, Item: "x", From: ptr(day("2026-07-01")), Status: NotEntered})
	for _, on := range []string{"2026-03-31", "2026-07-01"} {
		if _, v, ok := s.Amount("x", day(on)); ok || v.Status != NotEntered {
			t.Errorf("on %s: entered (%+v), want not entered", on, v)
		}
	}
	if v := s.On("missing", day("2026-01-01")); v.Status != NotEntered {
		t.Errorf("an unknown item: %+v", v)
	}
}

func TestSegmentsSplitAMonthAtAChange(t *testing.T) {
	s := setOf(version(1, false, 1500000, "", ""), version(2, false, 2500000, "2026-09-17", ""))
	got := s.Segments("x", day("2026-09-01"), day("2026-09-30"))
	if len(got) != 2 || got[0].Days() != 16 || got[1].Days() != 14 || *got[0].Version.Amount != 1500000 || *got[1].Version.Amount != 2500000 {
		t.Fatalf("September: %+v, want 16 days at 15,000 and 14 at 25,000", got)
	}
	if got := s.Segments("x", day("2026-10-01"), day("2026-10-31")); len(got) != 1 || got[0].Days() != 31 {
		t.Errorf("October: %+v, want one segment", got)
	}
	// A value that ends within the month.
	s = setOf(version(1, false, 100, "", "2026-06-10"))
	if got := s.Segments("x", day("2026-06-01"), day("2026-06-30")); len(got) != 2 || got[1].Version.Status != NotEntered || got[1].Days() != 20 {
		t.Errorf("June: %+v, want 10 days entered and 20 not", got)
	}
}
