package payroll

import (
	"bytes"
	"testing"

	"github.com/xuri/excelize/v2"
)

// InventedTemplate makes a blank ESIC-style template: a title row, then the header row. The
// headers are written like the portal's; nothing in it is real data.
func InventedTemplate(t testing.TB, headers ...string) []byte {
	t.Helper()
	f := excelize.NewFile()
	defer func() { _ = f.Close() }()
	_ = f.SetCellStr("Sheet1", "A1", "Monthly contribution template (invented for tests)")
	for i, h := range headers {
		cell, _ := excelize.CoordinatesToCellName(i+1, 2)
		_ = f.SetCellStr("Sheet1", cell, h)
	}
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

var portalHeaders = []string{"Sl. No", "IP Number (10 Digits)", "IP Name( Only alphabets and space )",
	"No of Days for which wages paid/payable during the month", "Total Monthly Wages",
	"Reason Code for Zero workings days(numeric only; provide 0 for all other reasons)", "Last Working Day( Format DD/MM/YYYY )"}

func TestTemplateIsMatchedAndFilled(t *testing.T) {
	data := InventedTemplate(t, portalHeaders...)
	tpl, err := ReadTemplate(data)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"", "ip", "name", "days", "wages", "reason", "last_working_day"}
	got := tpl.Suggest()
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("suggested %q, want %q", got, want)
		}
	}
	if tpl.HeaderRow != 2 || tpl.CheckFields(got) != "" {
		t.Fatalf("header row %d, check %q", tpl.HeaderRow, tpl.CheckFields(got))
	}
	if msg := tpl.CheckFields([]string{"", "ip", "ip", "days", "wages", "", ""}); msg == "" {
		t.Error("a field twice was accepted")
	}
	if msg := tpl.CheckFields([]string{"", "ip", "", "days", "wages", "", ""}); msg == "" {
		t.Error("no column for the name was accepted")
	}
	out, err := FillTemplate(data, tpl, got, []ESICLine{{IP: "1000000001", Name: "Test Person", Days: 30, Wages: 1800050}})
	if err != nil {
		t.Fatal(err)
	}
	f, err := excelize.OpenReader(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	for cell, want := range map[string]string{"A1": "Monthly contribution template (invented for tests)", "A3": "", "B3": "1000000001",
		"C3": "Test Person", "D3": "30", "E3": "18000.50", "B2": portalHeaders[1]} {
		if v, _ := f.GetCellValue("Sheet1", cell); v != want {
			t.Errorf("%s = %q, want %q", cell, v, want)
		}
	}
	// Other headers: another fingerprint, so the matching is asked for again.
	other, _ := ReadTemplate(InventedTemplate(t, append(portalHeaders, "New column")...))
	if other.Fingerprint == tpl.Fingerprint {
		t.Error("changed headers kept the fingerprint")
	}
	if _, err := ReadTemplate([]byte("not excel")); err == nil {
		t.Error("not a workbook was read")
	}
}
