package portal

import "testing"

func TestCSITANProblem(t *testing.T) {
	const tan = "MUMS12345A" // invented
	for _, c := range []struct {
		name, data, tan string
		ok              bool
	}{
		{"MUMS12345A301226.csi", "anything", tan, true},
		{"mums12345a301226.csi", "anything", tan, true},
		{"MUMT99999B301226.csi", "MUMS12345A", tan, false}, // another TAN's file
		{"challans.csi", "1^MUMS12345A^Test", tan, true},   // renamed, holds the TAN
		{"challans.csi", "1^MUMT99999B^Test", tan, false},
		{"MUMS12345A301226.csi", "x", "", false}, // the company has no TAN
	} {
		if got := CSITANProblem(c.name, []byte(c.data), c.tan); (got == "") != c.ok {
			t.Errorf("%s with TAN %q: %q, want ok %v", c.name, c.tan, got, c.ok)
		}
	}
}
