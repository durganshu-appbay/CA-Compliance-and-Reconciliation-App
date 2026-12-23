package onboarding

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/money"
)

// StateCount is one row of a state_counts answer.
type StateCount struct {
	State string `json:"state"`
	Count int64  `json:"count"`
}

// parseValue checks an answer sent by the screen and returns the JSON to store and the typed
// value that conditions and rules see. Money comes in as rupees text ("5,00,000" or "1250.50")
// and is stored as whole paise; states must be known GST state codes.
func parseValue(q Question, raw json.RawMessage, states []string) (stored json.RawMessage, typed any, err error) {
	dec := func(v any) error {
		d := json.NewDecoder(bytes.NewReader(raw))
		d.DisallowUnknownFields()
		return d.Decode(v)
	}
	switch q.Type {
	case TypeYesNo:
		var b bool
		if dec(&b) != nil {
			return nil, nil, errors.New("must be yes or no")
		}
		typed = b
	case TypeSingle:
		var s string
		if dec(&s) != nil || !slices.ContainsFunc(q.Options, func(o Option) bool { return o.Value == s }) {
			return nil, nil, errors.New("is not one of the choices")
		}
		typed = s
	case TypeMulti:
		var ss []string
		if dec(&ss) != nil {
			return nil, nil, errors.New("must be a list of choices")
		}
		for _, s := range ss {
			if !slices.ContainsFunc(q.Options, func(o Option) bool { return o.Value == s }) {
				return nil, nil, errors.New(s + " is not one of the choices")
			}
		}
		slices.Sort(ss)
		typed = slices.Compact(ss)
	case TypeMoney:
		var s string
		if dec(&s) != nil {
			return nil, nil, errors.New("must be an amount in rupees")
		}
		p, err := money.Parse(strings.TrimPrefix(strings.TrimSpace(s), "₹"))
		if err != nil {
			return nil, nil, errors.New("must be an amount in rupees, with at most two decimals")
		}
		if p < 0 && !q.AllowNegative {
			return nil, nil, errors.New("cannot be negative")
		}
		typed = int64(p)
	case TypeInteger:
		var n int64
		if dec(&n) != nil || n < 0 {
			return nil, nil, errors.New("must be a whole number, 0 or more")
		}
		typed = n
	case TypeDate:
		var s string
		if dec(&s) != nil {
			return nil, nil, errors.New("must be a date")
		}
		if _, err := time.Parse(time.DateOnly, s); err != nil {
			return nil, nil, errors.New("must be a date")
		}
		typed = s
	case TypeText:
		var s string
		if dec(&s) != nil {
			return nil, nil, errors.New("must be text")
		}
		typed = strings.TrimSpace(s)
	case TypeStates:
		var ss []string
		if dec(&ss) != nil {
			return nil, nil, errors.New("must be a list of states")
		}
		for _, s := range ss {
			if !slices.Contains(states, s) {
				return nil, nil, errors.New(s + " is not a known state")
			}
		}
		slices.Sort(ss)
		typed = slices.Compact(ss)
	case TypeStateCounts:
		var rows []StateCount
		if dec(&rows) != nil {
			return nil, nil, errors.New("must be a list of states with counts")
		}
		for i, r := range rows {
			if !slices.Contains(states, r.State) {
				return nil, nil, errors.New(r.State + " is not a known state")
			}
			if r.Count < 0 {
				return nil, nil, errors.New("counts cannot be negative")
			}
			if slices.IndexFunc(rows, func(x StateCount) bool { return x.State == r.State }) != i {
				return nil, nil, errors.New(r.State + " is listed twice")
			}
		}
		typed = rows
	default:
		return nil, nil, errors.New("unknown question type")
	}
	stored, err = json.Marshal(typed)
	return stored, typed, err
}

// typedFromStored turns a stored answer back into its typed value.
func typedFromStored(q Question, stored []byte) (any, error) {
	switch q.Type {
	case TypeYesNo:
		var b bool
		err := json.Unmarshal(stored, &b)
		return b, err
	case TypeMoney, TypeInteger:
		var n int64
		err := json.Unmarshal(stored, &n)
		return n, err
	case TypeMulti, TypeStates:
		var ss []string
		err := json.Unmarshal(stored, &ss)
		return ss, err
	case TypeStateCounts:
		var rows []StateCount
		err := json.Unmarshal(stored, &rows)
		return rows, err
	default:
		var s string
		err := json.Unmarshal(stored, &s)
		return s, err
	}
}
