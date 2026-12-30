package payroll

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"
)

// ESICField is one of the values the app puts in the ESIC monthly contribution file.
type ESICField struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Required bool   `json:"required"`
}

// ESICFields are the values the app can fill; the required ones must each have a column.
var ESICFields = []ESICField{
	{"ip", "IP number", true},
	{"name", "IP name", true},
	{"days", "Days for which wages were paid", true},
	{"wages", "Total monthly wages (rupees)", true},
	{"reason", "Reason code for zero working days", false},
	{"last_working_day", "Last working day (DD/MM/YYYY)", false},
}

// ErrNotTemplate is wrapped by errors about an uploaded template.
var ErrNotTemplate = errors.New("payroll: not an ESIC template")

// Template is the header row of an uploaded ESIC template.
type Template struct {
	Sheet       string
	HeaderRow   int // 1-based
	Headers     []string
	Fingerprint string // changes when the headers change
}

// ReadTemplate finds the header row of the template's first sheet: the first row with at least
// two cells filled.
func ReadTemplate(data []byte) (Template, error) {
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		return Template{}, fmt.Errorf("%w: %s", ErrNotTemplate, "it is not an Excel .xlsx file (save the portal's .xls template as .xlsx)")
	}
	defer func() { _ = f.Close() }()
	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		return Template{}, fmt.Errorf("%w: %s", ErrNotTemplate, "it has no sheet")
	}
	rows, err := f.GetRows(sheets[0])
	if err != nil {
		return Template{}, err
	}
	for i, r := range rows {
		filled := 0
		for _, c := range r {
			if strings.TrimSpace(c) != "" {
				filled++
			}
		}
		if filled < 2 {
			continue
		}
		t := Template{Sheet: sheets[0], HeaderRow: i + 1, Headers: make([]string, len(r))}
		for j, c := range r {
			t.Headers[j] = strings.Join(strings.Fields(c), " ")
		}
		sum := sha256.Sum256([]byte(strings.ToLower(strings.Join(t.Headers, "\x1f"))))
		t.Fingerprint = hex.EncodeToString(sum[:])
		return t, nil
	}
	return Template{}, fmt.Errorf("%w: %s", ErrNotTemplate, "no header row was found on its first sheet")
}

// Suggest guesses our field for each column from its header; "" when none fits. A person
// confirms or changes it before it is used.
func (t Template) Suggest() []string {
	out := make([]string, len(t.Headers))
	used := map[string]bool{}
	for i, h := range t.Headers {
		h = strings.ToLower(h)
		var f string
		switch {
		case strings.Contains(h, "ip number"), strings.Contains(h, "insurance number"):
			f = "ip"
		case strings.Contains(h, "reason"):
			f = "reason"
		case strings.Contains(h, "last working"):
			f = "last_working_day"
		case strings.Contains(h, "name"):
			f = "name"
		case strings.Contains(h, "days"):
			f = "days"
		case strings.Contains(h, "wages"):
			f = "wages"
		}
		if f != "" && !used[f] {
			out[i], used[f] = f, true
		}
	}
	return out
}

// CheckFields checks a matching of our fields to the template's columns: one per column, each
// known, none twice, every required one present. It returns the message for the screen, or "".
func (t Template) CheckFields(fields []string) string {
	if len(fields) != len(t.Headers) {
		return "Choose a field (or none) for each of the template's " + strconv.Itoa(len(t.Headers)) + " columns."
	}
	known := map[string]bool{}
	for _, f := range ESICFields {
		known[f.Key] = true
	}
	seen := map[string]bool{}
	for _, f := range fields {
		if f == "" {
			continue
		}
		if !known[f] {
			return "\"" + f + "\" is not a field the app fills."
		}
		if seen[f] {
			return "A field is chosen for two columns."
		}
		seen[f] = true
	}
	for _, f := range ESICFields {
		if f.Required && !seen[f.Key] {
			return "Choose a column for " + f.Label + "."
		}
	}
	return ""
}

// FillTemplate fills a copy of the template: one row per insured person under the header row, our
// fields in the confirmed columns, as text (as the portal reads them). Other cells are untouched.
func FillTemplate(data []byte, t Template, fields []string, lines []ESICLine) ([]byte, error) {
	f, err := excelize.OpenReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	for r, l := range lines {
		values := map[string]string{"ip": l.IP, "name": l.Name, "days": strconv.Itoa(l.Days), "wages": rupeesText(l.Wages),
			"reason": l.Reason, "last_working_day": l.LastWorkingDay}
		for c, field := range fields {
			if field == "" {
				continue
			}
			cell, _ := excelize.CoordinatesToCellName(c+1, t.HeaderRow+1+r)
			if err := f.SetCellStr(t.Sheet, cell, values[field]); err != nil {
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
