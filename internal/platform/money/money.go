// Package money holds amounts as whole paise in int64. Floating point is never used.
package money

import (
	"errors"
	"strconv"
	"strings"
)

// Paise is an amount in whole paise (1 rupee = 100 paise).
type Paise int64

var errInvalid = errors.New("money: invalid amount")

// Parse reads a rupee amount such as "1,23,456.78" or "-12.5".
// Commas are allowed between digits; at most two decimal places are allowed.
func Parse(s string) (Paise, error) {
	s = strings.TrimSpace(s)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")

	whole, frac, hasDot := strings.Cut(s, ".")
	if whole == "" || (hasDot && (frac == "" || len(frac) > 2)) {
		return 0, errInvalid
	}
	if strings.HasPrefix(whole, ",") || strings.HasSuffix(whole, ",") || strings.Contains(whole, ",,") {
		return 0, errInvalid
	}
	whole = strings.ReplaceAll(whole, ",", "")
	for len(frac) < 2 {
		frac += "0"
	}
	digits := whole + frac
	for _, r := range digits {
		if r < '0' || r > '9' {
			return 0, errInvalid
		}
	}

	// Parse as unsigned so that the most negative int64 also fits.
	u, err := strconv.ParseUint(digits, 10, 64)
	if err != nil {
		return 0, errInvalid
	}
	if neg {
		if u > 1<<63 {
			return 0, errInvalid
		}
		return Paise(-int64(u - 1) - 1), nil
	}
	if u > 1<<63-1 {
		return 0, errInvalid
	}
	return Paise(u), nil
}

// String formats the amount in rupees with Indian digit grouping, for example "1,23,456.78".
func (p Paise) String() string {
	var u uint64
	sign := ""
	if p < 0 {
		sign = "-"
		u = uint64(-(p + 1)) + 1 // avoids overflow for the most negative value
	} else {
		u = uint64(p)
	}
	digits := strconv.FormatUint(u, 10)
	for len(digits) < 3 {
		digits = "0" + digits
	}
	whole, frac := digits[:len(digits)-2], digits[len(digits)-2:]
	return sign + groupIndian(whole) + "." + frac
}

// groupIndian puts a comma after the last three digits, then after every two.
func groupIndian(d string) string {
	if len(d) <= 3 {
		return d
	}
	head, tail := d[:len(d)-3], d[len(d)-3:]
	var parts []string
	for len(head) > 2 {
		parts = append([]string{head[len(head)-2:]}, parts...)
		head = head[:len(head)-2]
	}
	parts = append([]string{head}, parts...)
	return strings.Join(parts, ",") + "," + tail
}
