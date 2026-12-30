package portal

import (
	"regexp"
	"strings"
)

var csiTANRe = regexp.MustCompile(`^[A-Z]{4}[0-9]{5}[A-Z]`)

// CSITANProblem checks that a challan file (.csi) is the company's: FVU's help names the file by
// the TAN and the download date (such as MUMM11111A040909.csi), so a name that starts with a TAN
// must start with the company's. A renamed file must at least hold the company's TAN. The file's
// own layout is not published, so its content is not read further; it is passed to FVU unchanged
// (it carries a check value). It returns the message for the screen, or "".
func CSITANProblem(name string, data []byte, companyTAN string) string {
	if companyTAN == "" {
		return "Enter the company's TAN in its details first: the challan file is checked against it."
	}
	base := strings.ToUpper(name[strings.LastIndexAny(name, `/\`)+1:])
	if tan := csiTANRe.FindString(base); tan != "" {
		if tan != companyTAN {
			return "This challan file is for TAN " + tan + ", not the company's TAN " + companyTAN + "."
		}
		return ""
	}
	if !strings.Contains(strings.ToUpper(string(data)), companyTAN) {
		return "This file does not show the company's TAN " + companyTAN + ". Upload the .csi file downloaded for that TAN, under its own name."
	}
	return ""
}
