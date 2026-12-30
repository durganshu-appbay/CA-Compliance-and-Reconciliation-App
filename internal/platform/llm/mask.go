package llm

import (
	"regexp"
	"sort"
	"strings"
)

var (
	gstinRe  = regexp.MustCompile(`(?i)\b[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z][0-9A-Z]Z[0-9A-Z]\b`)
	panRe    = regexp.MustCompile(`(?i)\b[A-Z]{5}[0-9]{4}[A-Z]\b`)
	emailRe  = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}`)
	numberRe = regexp.MustCompile(`[0-9][0-9,]*(\.[0-9]+)?`) // amounts, phone and account numbers, dates
)

// Mask removes from text what must not leave the app (rule 3): GSTINs, PANs, e-mail addresses,
// every number (amounts, phone and account numbers, dates), and the given names (of the client
// company, its parties and people), whatever their case. Longer names are removed first.
func Mask(text string, names []string) string {
	text = gstinRe.ReplaceAllString(text, "[GSTIN]")
	text = panRe.ReplaceAllString(text, "[PAN]")
	text = emailRe.ReplaceAllString(text, "[EMAIL]")
	sorted := make([]string, 0, len(names))
	for _, n := range names {
		if n = strings.TrimSpace(n); n != "" {
			sorted = append(sorted, n)
		}
	}
	sort.Slice(sorted, func(i, j int) bool { return len(sorted[i]) > len(sorted[j]) })
	for _, n := range sorted {
		text = regexp.MustCompile(`(?i)`+regexp.QuoteMeta(n)).ReplaceAllString(text, "[NAME]")
	}
	return numberRe.ReplaceAllString(text, "[NUMBER]")
}
