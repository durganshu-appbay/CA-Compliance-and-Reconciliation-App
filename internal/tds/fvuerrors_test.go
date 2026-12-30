package tds

import "testing"

func TestParseFVUErrors(t *testing.T) {
	got := parseFVUErrors("12^CD^1^1^NA^T-FV-3141^Challan details mentioned in the statement not present in the challan file imported\r\n\r\nsomething else\n")
	if len(got) != 2 {
		t.Fatalf("%+v", got)
	}
	if e := got[0]; e.Line != "12" || e.Record != "CD" || e.Code != "T-FV-3141" || e.Plain == "" ||
		e.Message != "Challan details mentioned in the statement not present in the challan file imported" {
		t.Errorf("first: %+v", e)
	}
	if e := got[1]; e.Code != "" || e.Message != "something else" || e.Plain != "" {
		t.Errorf("an unknown line: %+v", e)
	}
}
