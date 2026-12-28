// Package tallytest runs a fake TallyPrime HTTP server that replays replies recorded from a real
// TallyPrime with the invented test company (see tools/tallyrecord). Replies are kept in
// internal/tally/testdata/<state>, one file per request, named by tally.RecordingName. A
// request with no recorded reply gets HTTP 400, so a test fails instead of reading nothing.
package tallytest

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tally"
)

// States recorded in testdata.
const (
	// Base is the test company as imported: April and May 2026.
	Base = "base"
	// Changed is Base after one voucher was altered and one deleted in Tally.
	Changed = "changed"
)

// Dir is the folder with the recorded states.
func Dir() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "testdata")
}

// Fake is a fake TallyPrime. Close it when done.
type Fake struct {
	*httptest.Server
	mu    sync.Mutex
	state string
}

// New starts a fake replaying the Base state.
func New() *Fake {
	f := &Fake{state: Base}
	f.Server = httptest.NewServer(http.HandlerFunc(f.serve))
	return f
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
	state := f.state
	f.mu.Unlock()
	data, err := os.ReadFile(filepath.Join(Dir(), state, name))
	if err != nil {
		http.Error(w, "no recorded reply for "+name, http.StatusBadRequest)
		return
	}
	_, _ = w.Write(data)
}
