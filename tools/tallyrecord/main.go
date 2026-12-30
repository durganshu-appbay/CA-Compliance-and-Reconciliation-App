// Command tallyrecord records TallyPrime's replies to the requests a sync makes, as test data
// for internal/tally/tallytest. Development only.
//
// It refuses to record unless the only company open in TallyPrime is the invented test
// company, so that no client data can end up in the repository.
//
//	go run ./tools/tallyrecord -state base
//	go run ./tools/tallyrecord -state changed -after 19
//	go run ./tools/tallyrecord -state pushed -push -after 35
//
// -push first creates tallytest.PushVoucher in the test company, as the app's push would, and
// records Tally's answer; delete that voucher in TallyPrime afterwards.
package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tally"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/tally/tallytest"
)

// testCompany is the invented company the test data is recorded from. It is fixed on purpose.
const testCompany = "Test Softworks Pvt Ltd"

func main() {
	url := flag.String("url", envOr("CA_TALLY_URL", "http://localhost:9000"), "TallyPrime's address")
	state := flag.String("state", "", "the state to record, such as base or changed (a folder under -dir)")
	fyText := flag.String("fy", "2026-27", "the financial year")
	after := flag.Int64("after", 0, "also record a changes sync past this alteration number")
	push := flag.Bool("push", false, "first push the test voucher and record Tally's answer")
	dir := flag.String("dir", filepath.Join("internal", "tally", "testdata"), "where states are kept")
	flag.Parse()
	if err := run(*url, *state, *fyText, *after, *dir, *push); err != nil {
		fmt.Fprintln(os.Stderr, "tallyrecord:", err)
		os.Exit(1)
	}
}

func run(url, state, fyText string, after int64, dir string, push bool) error {
	if state == "" || filepath.Base(state) != state {
		return errors.New("give -state, a plain folder name")
	}
	fy, err := tally.ParseFY(fyText)
	if err != nil {
		return err
	}
	ctx := context.Background()

	// Check before recording anything: only the invented company may be open.
	open, err := tally.NewClient(url).Companies(ctx)
	if err != nil {
		return err
	}
	if len(open) != 1 || open[0].Name != testCompany {
		return fmt.Errorf("refused: %d companies are open in TallyPrime; close all but %q", len(open), testCompany)
	}

	out := filepath.Join(dir, state)
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	rec := &recorder{base: http.DefaultTransport, dir: out}
	c := tally.NewClientWithHTTP(url, &http.Client{Transport: rec, Timeout: 5 * time.Minute})
	if push {
		req, err := tally.VoucherXML(testCompany, tallytest.PushVoucher)
		if err != nil {
			return err
		}
		res, err := c.Import(ctx, req)
		if err != nil {
			return err
		}
		if res.Created != 1 {
			return fmt.Errorf("the push was refused: %v", res.LineErrors)
		}
		fmt.Printf("pushed: master ID %d\n", res.LastVoucherID)
	}
	if _, err := c.Companies(ctx); err != nil {
		return err
	}
	if _, err := tally.Fetch(ctx, c, testCompany, fy, 0); err != nil {
		return err
	}
	if after > 0 {
		if _, err := tally.Fetch(ctx, c, testCompany, fy, after); err != nil {
			return err
		}
	}
	fmt.Printf("recorded %d replies in %s\n", rec.count, out)
	return nil
}

// recorder saves each reply in dir, in the file tally.RecordingName gives its request.
type recorder struct {
	base  http.RoundTripper
	dir   string
	count int
}

func (r *recorder) RoundTrip(req *http.Request) (*http.Response, error) {
	body, err := io.ReadAll(req.Body)
	if err != nil {
		return nil, err
	}
	name, ok := tally.RecordingName(body)
	if !ok {
		return nil, errors.New("a request without an ID")
	}
	req.Body = io.NopCloser(bytes.NewReader(body))
	res, err := r.base.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	reply, err := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(r.dir, name), reply, 0o644); err != nil {
		return nil, err
	}
	r.count++
	res.Body = io.NopCloser(bytes.NewReader(reply))
	return res, nil
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
