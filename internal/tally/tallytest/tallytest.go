// Package tallytest runs a fake TallyPrime HTTP server that replays replies recorded from a real
// TallyPrime with the invented test company (see tools/tallyrecord). Replies are kept in
// internal/tally/testdata/<state>, one file per request, named by tally.RecordingName. A
// request with no recorded reply gets HTTP 400, so a test fails instead of reading nothing.
package tallytest

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tally"
)

// States recorded in testdata.
const (
	// Base is the test company as imported: April and May 2026.
	Base = "base"
	// Changed is Base after one voucher was altered and one deleted in Tally.
	Changed = "changed"
	// PrePush is the test company before PushVoucher was pushed: Changed, after the checks of
	// the test checklist (Payment 3 deleted, Sales 6 altered) and Sales 4 made again as Sales 8.
	PrePush = "prepush"
	// Pushed is PrePush with PushVoucher created by an import; its ca-import.xml is Tally's answer.
	Pushed = "pushed"
)

// PushVoucher is the voucher pushed to record the Pushed state: the supplier's invoice PSC/102,
// which internal/recon/testdata/gstr2b-missing-202604.json has and the books do not. Invented.
var PushVoucher = tally.NewVoucher{
	Type: "Purchase", Date: apr2, Reference: "PSC/102", ReferenceDate: apr2,
	Party: "Paper Supplies Co", PartyGSTIN: "27AAGFP2222B1ZT", Narration: "CA app push CA-PUSH-1: invented test entry",
	Lines: []tally.Line{{Ledger: "Paper Supplies Co", Amount: 118000}, {Ledger: "Purchase 18%", Amount: -100000},
		{Ledger: "Input CGST", Amount: -9000}, {Ledger: "Input SGST", Amount: -9000}},
}

var apr2 = time.Date(2026, 4, 2, 0, 0, 0, 0, time.UTC)

// Dir is the folder with the recorded states.
func Dir() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "testdata")
}

// Fake is a fake TallyPrime. Close it when done.
type Fake struct {
	*httptest.Server
	mu       sync.Mutex
	state    string
	onImport string
	imports  [][]byte
}

// New starts a fake replaying the Base state.
func New() *Fake {
	f := &Fake{state: Base}
	f.Server = httptest.NewServer(http.HandlerFunc(f.serve))
	return f
}

// AfterImport makes the fake answer an import (a push) from state's ca-import.xml and then
// replay state, as Tally holds the pushed voucher from then on.
func (f *Fake) AfterImport(state string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.onImport = state
}

// Imports returns the import requests the fake has had.
func (f *Fake) Imports() [][]byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([][]byte(nil), f.imports...)
}

// SetState switches the recorded state the fake replays.
func (f *Fake) SetState(state string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.state = state
}

func (f *Fake) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	name, ok := tally.RecordingName(body)
	if !ok {
		http.Error(w, "unexpected request", http.StatusBadRequest)
		return
	}
	f.mu.Lock()
	if bytes.Contains(body, []byte("<TALLYREQUEST>Import Data</TALLYREQUEST>")) {
		f.imports = append(f.imports, body)
		if f.onImport == "" {
			f.mu.Unlock()
			http.Error(w, "the fake takes no imports; call AfterImport", http.StatusBadRequest)
			return
		}
		f.state = f.onImport
	}
	state := f.state
	f.mu.Unlock()
	data, err := os.ReadFile(filepath.Join(Dir(), state, name))
	if err != nil {
		http.Error(w, "no recorded reply for "+name, http.StatusBadRequest)
		return
	}
	_, _ = w.Write(data)
}
