// Package tallytest runs a fake TallyPrime HTTP server that replays the saved replies in
// internal/tally/testdata for the invented test company (April and May 2026).
package tallytest

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

var fromDate = regexp.MustCompile(`<SVFROMDATE>(\d{6})\d\d</SVFROMDATE>`)

// Dir is the folder with the saved replies.
func Dir() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "testdata")
}

// New starts the fake. Close it when done. A voucher request returns the saved month of its
// from-date (an empty collection when there is none); any other request gets HTTP 400.
func New() *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		req := string(body)
		var file string
		switch {
		case strings.Contains(req, "<ID>CALedgers</ID>"):
			file = "ledgers.xml"
		case strings.Contains(req, "<ID>CASalesVouchers</ID>"):
			m := fromDate.FindStringSubmatch(req)
			if m == nil {
				http.Error(w, "no from-date", http.StatusBadRequest)
				return
			}
			file = "vouchers-" + m[1] + ".xml"
		default:
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		data, err := os.ReadFile(filepath.Join(Dir(), file))
		if os.IsNotExist(err) {
			data = []byte(`<ENVELOPE><HEADER><STATUS>1</STATUS></HEADER><BODY><DATA><COLLECTION/></DATA></BODY></ENVELOPE>`)
		} else if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		_, _ = w.Write(data)
	}))
}
