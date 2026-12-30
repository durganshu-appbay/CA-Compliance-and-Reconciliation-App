package tds

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/money"
)

// RateIssue is a deduction whose tax differs from the tax at the section's rate, or that cannot
// be checked.
type RateIssue struct {
	Deduction Deduction
	Section   string
	RateBP    int64       // the rate applied in the check, 0 when none
	Expected  money.Paise // the tax at that rate, rounded to the rupee
	Checked   bool        // false: a note, the rate is not known
	Reason    string
}

// CheckRates works out each deduction's tax at its section's rate (the higher no-PAN rate when
// the deductee has no PAN), rounded to the nearest rupee, and returns the deductions whose tax
// differs, and notes for those that cannot be checked. [ASSUMPTION] needs CA check; thresholds
// (below which no tax is deducted) are not applied.
func CheckRates(ds []Deduction, section func(ledgerGUID string) string, rateFor func(section, kind string, on time.Time) (int64, bool), noPAN func(section string, on time.Time) (int64, bool)) []RateIssue {
	var out []RateIssue
	for _, d := range ds {
		sec := section(d.LedgerGUID)
		if sec == "" {
			out = append(out, RateIssue{Deduction: d, Reason: fmt.Sprintf("the TDS ledger %q has no section code; choose it on the TDS tab", d.Ledger)})
			continue
		}
		bp, ok := rateFor(sec, DeducteeKind(d.PAN), d.Date)
		if !ok {
			out = append(out, RateIssue{Deduction: d, Section: sec, Reason: "no rate is entered for section " + sec})
			continue
		}
		reason := ""
		if !panRe.MatchString(d.PAN) {
			np, ok := noPAN(sec, d.Date)
			if !ok {
				out = append(out, RateIssue{Deduction: d, Section: sec, Reason: "the deductee has no PAN and no no-PAN rate is entered"})
				continue
			}
			if np > bp {
				bp = np
			}
			reason = "the deductee has no PAN in the books, so the higher no-PAN rate applies"
		}
		expected := roundRupee(money.Paise(int64(d.Amount) * bp / 10000))
		if expected != d.Tax {
			out = append(out, RateIssue{Deduction: d, Section: sec, RateBP: bp, Expected: expected, Checked: true, Reason: reason})
		}
	}
	return out
}

// roundRupee rounds paise to the nearest whole rupee, half up.
func roundRupee(p money.Paise) money.Paise {
	if p < 0 {
		return -roundRupee(-p)
	}
	return (p + 50) / 100 * 100
}

// FVUResult is what the government's File Validation Utility said about a file.
type FVUResult struct {
	Valid  bool     `json:"valid"`  // FVU made the upload file
	Errors []string `json:"errors"` // each line of FVU's error file
	Note   string   `json:"note"`   // when FVU found no error but made no upload file
	Upload []byte   `json:"-"`      // the .fvu upload file, when valid
}

// ErrNoFVU means FVU is not set up (CA_FVU_DIR).
var ErrNoFVU = errors.New("tds: the FVU utility is not set up on this server (CA_FVU_DIR)")

// RunFVU validates a Form 140 text file with FVU version 1.2 (TDS_STANDALONE_FVU_1.2.jar in
// dir) through its command line: input file, an output folder, 0, the version, 0, challan file. FVU needs a
// desktop session (it builds a window); java must be on PATH.
func RunFVU(ctx context.Context, dir, text, csi string) (FVUResult, error) {
	if dir == "" {
		return FVUResult{}, ErrNoFVU
	}
	jar := filepath.Join(dir, "TDS_STANDALONE_FVU_1.2.jar")
	if _, err := os.Stat(jar); err != nil {
		return FVUResult{}, fmt.Errorf("%w: %v", ErrNoFVU, err)
	}
	work, err := os.MkdirTemp("", "ca-fvu-*")
	if err != nil {
		return FVUResult{}, err
	}
	defer func() { _ = os.RemoveAll(work) }()
	in := filepath.Join(work, "FORM140.txt") // FVU allows 12 characters
	if err := os.WriteFile(in, []byte(text), 0o600); err != nil {
		return FVUResult{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	// FVU cuts its second argument at the last separator to find the output folder.
	// The seventh argument is the challan file (.csi) downloaded from the e-filing portal for the
	// TAN; FVU needs it for every challan that paid tax.
	cmd := exec.CommandContext(ctx, "java", "-jar", jar, in, filepath.Join(work, "out"), work, "0", "1.2", "0", csi)
	cmd.Dir = dir
	if err := cmd.Start(); err != nil {
		return FVUResult{}, fmt.Errorf("tds: FVU did not start: %w", err)
	}
	// After a valid file FVU shows a dialog and waits for a click, so the result is read as soon as
	// FVU has written it, and FVU is then stopped.
	done := make(chan struct{})
	var waitErr error
	go func() { waitErr = cmd.Wait(); close(done) }()
	results := []string{filepath.Join(work, "FORM140.err"), filepath.Join(work, "FORM140.fvu")}
	lastSize := int64(-1)
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
wait:
	for {
		select {
		case <-done:
			if waitErr != nil && !written(results) {
				return FVUResult{}, fmt.Errorf("tds: FVU stopped without a result: %v", waitErr)
			}
			break wait
		case <-ctx.Done():
			_ = cmd.Process.Kill()
			return FVUResult{}, fmt.Errorf("tds: FVU took too long")
		case <-tick.C:
			if size := totalSize(results); size > 0 && size == lastSize {
				_ = cmd.Process.Kill()
				<-done // FVU was stopped on purpose
				break wait
			} else {
				lastSize = size
			}
		}
	}
	if errs, err := os.ReadFile(filepath.Join(work, "FORM140.err")); err == nil {
		var lines []string
		for _, l := range strings.Split(strings.ReplaceAll(string(errs), "\r\n", "\n"), "\n") {
			if strings.TrimSpace(l) != "" {
				lines = append(lines, strings.TrimSpace(l))
			}
		}
		return FVUResult{Errors: lines}, nil
	}
	upload, err := os.ReadFile(filepath.Join(work, "FORM140.fvu"))
	if err != nil {
		// FVU 1.2 found no error in the file but makes the upload file only with the challan
		// file (.csi) of the TAN.
		return FVUResult{Note: "FVU found no errors. It makes the upload file only with the challan file (.csi) downloaded from the e-filing portal for the TAN."}, nil
	}
	return FVUResult{Valid: true, Upload: upload}, nil
}

// written reports whether any of the files exists.
func written(paths []string) bool { return totalSize(paths) > 0 }

// totalSize adds the sizes of the files that exist.
func totalSize(paths []string) int64 {
	var n int64
	for _, p := range paths {
		if st, err := os.Stat(p); err == nil {
			n += st.Size()
		}
	}
	return n
}
