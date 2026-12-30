// Package compliance holds the values the app's calculations use: due dates, thresholds, tax,
// interest and TDS rates, EPF/ESI rates and ceilings, QRMP state groups and form-number start
// dates (migration 00021). Each value has dated versions; a firm's own version overrides the
// shipped one for that firm only. Calculations read the version in force on the relevant date;
// an unconfirmed version is used but shown as needing a CA check, and a missing one is "Not
// entered" and never guessed.
package compliance

import (
	"context"
	"encoding/json"
	"time"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/dbgen"
)

// Status of the value in force.
type Status string

const (
	Confirmed    Status = "confirmed"
	NeedsCACheck Status = "needs_ca_check"
	NotEntered   Status = "not_entered"
)

// Version is one dated version of a value, as one firm sees it.
type Version struct {
	ID          int64           `json:"id"`
	Item        string          `json:"item"`
	FirmOwn     bool            `json:"firmOwn"` // false: shipped with the app
	Amount      *int64          `json:"amount"`  // paise, a count or basis points, by the item's unit
	Params      json.RawMessage `json:"params,omitempty"`
	From        *time.Time      `json:"-"`
	To          *time.Time      `json:"-"`
	FromText    string          `json:"from"` // YYYY-MM-DD, "" from the beginning
	ToText      string          `json:"to"`   // "" with no end
	Source      string          `json:"source"`
	Note        string          `json:"note"`
	AddedBy     string          `json:"addedBy"` // "" when shipped with the app
	AddedAt     time.Time       `json:"addedAt"`
	ConfirmedBy string          `json:"confirmedBy"`
	ConfirmedAt *time.Time      `json:"confirmedAt"`
	Status      Status          `json:"status"`
}

// Entered reports whether the version holds a value.
func (v Version) Entered() bool { return v.Amount != nil || len(v.Params) > 0 }

func (v Version) covers(d time.Time) bool {
	return (v.From == nil || !d.Before(*v.From)) && (v.To == nil || !d.After(*v.To))
}

// beats reports whether v takes precedence over w when both cover a date: the later start, then
// the firm's own, then the newer row.
func (v Version) beats(w Version) bool {
	vf, wf := startOf(v), startOf(w)
	switch {
	case !vf.Equal(wf):
		return vf.After(wf)
	case v.FirmOwn != w.FirmOwn:
		return v.FirmOwn
	}
	return v.ID > w.ID
}

func startOf(v Version) time.Time {
	if v.From == nil {
		return time.Time{}
	}
	return *v.From
}

// Set is the versions of some items, for one firm.
type Set struct {
	items map[string][]Version
}

// Load reads every version a firm sees of the items whose id starts with prefix ("" for all).
func Load(ctx context.Context, q *dbgen.Queries, firmID int64, prefix string) (*Set, error) {
	rows, err := q.ComplianceValuesOfFirm(ctx, dbgen.ComplianceValuesOfFirmParams{FirmID: firmID, Prefix: prefix})
	if err != nil {
		return nil, err
	}
	s := &Set{items: map[string][]Version{}}
	for _, r := range rows {
		v := Version{ID: r.ID, Item: r.ItemID, FirmOwn: r.FirmID.Valid, Source: r.Source, Note: r.Note,
			AddedBy: r.AddedByName, AddedAt: r.AddedAt.Time, ConfirmedBy: r.ConfirmedByName, Status: NeedsCACheck}
		if r.Amount.Valid {
			a := r.Amount.Int64
			v.Amount = &a
		}
		if len(r.Params) > 0 && string(r.Params) != "null" {
			v.Params = json.RawMessage(r.Params)
		}
		if r.EffectiveFrom.Valid {
			t := r.EffectiveFrom.Time
			v.From, v.FromText = &t, t.Format(time.DateOnly)
		}
		if r.EffectiveTo.Valid {
			t := r.EffectiveTo.Time
			v.To, v.ToText = &t, t.Format(time.DateOnly)
		}
		if r.ConfirmedAt.Valid {
			t := r.ConfirmedAt.Time
			v.ConfirmedAt, v.Status = &t, Confirmed
		}
		if !v.Entered() {
			v.Status = NotEntered
		}
		s.items[r.ItemID] = append(s.items[r.ItemID], v)
	}
	return s, nil
}

// Versions lists an item's versions, oldest first.
func (s *Set) Versions(item string) []Version { return s.items[item] }

// On is the version of an item in force on a date. With none, it is an empty version with the
// status NotEntered.
func (s *Set) On(item string, d time.Time) Version {
	var best *Version
	for i := range s.items[item] {
		v := &s.items[item][i]
		if v.covers(d) && (best == nil || v.beats(*best)) {
			best = v
		}
	}
	if best == nil {
		return Version{Item: item, Status: NotEntered}
	}
	return *best
}

// Amount is the amount in force on a date; ok is false when it is not entered.
func (s *Set) Amount(item string, d time.Time) (amount int64, v Version, ok bool) {
	v = s.On(item, d)
	if v.Amount == nil {
		return 0, v, false
	}
	return *v.Amount, v, true
}

// Segment is a stretch of days, both ends included, with one version in force.
type Segment struct {
	From, To time.Time
	Version  Version
}

// Days is the number of days in the segment.
func (g Segment) Days() int { return int(g.To.Sub(g.From).Hours()/24) + 1 }

// Segments splits the days from..to (dates, both included) wherever the version in force changes.
func (s *Set) Segments(item string, from, to time.Time) []Segment {
	bounds := map[time.Time]bool{}
	for _, v := range s.items[item] {
		if v.From != nil && v.From.After(from) && !v.From.After(to) {
			bounds[*v.From] = true
		}
		if v.To != nil && !v.To.Before(from) && v.To.Before(to) {
			bounds[v.To.AddDate(0, 0, 1)] = true
		}
	}
	var out []Segment
	start := from
	for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
		next := d.AddDate(0, 0, 1)
		if next.After(to) || bounds[next] {
			v := s.On(item, start)
			if n := len(out); n > 0 && out[n-1].Version.ID == v.ID && out[n-1].Version.Status == v.Status {
				out[n-1].To = d
			} else {
				out = append(out, Segment{From: start, To: d, Version: v})
			}
			start = next
		}
	}
	return out
}
