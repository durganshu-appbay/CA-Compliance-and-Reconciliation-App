package tds

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/money"
)

// Deductor is what Form 140's batch header needs about the deductor and the person responsible.
type Deductor struct {
	Name, PAN, TAN, Type                                string
	Address                                             [5]string
	State, Pincode, Email, Phone                        string
	RespName, RespDesignation, RespPAN, RespAddress     string
	RespState, RespPincode, RespEmail, RespPhone, GSTIN string
}

// Challan is a TDS payment with what Tally does not hold.
type Challan struct {
	Payment       Payment
	BSR, Serial   string
	Interest, Fee money.Paise
	Others        money.Paise
}

// Statement is one quarter's Form 140.
type Statement struct {
	TaxYear  int    // the year the tax year starts: 2026 for 2026-27
	Quarter  string // Q1 .. Q4
	Created  time.Time
	Deductor Deductor
	Challans []Challan
	Lines    []Allocation // the quarter's deductions, each with the challan that paid it
	Section  func(ledgerGUID string) string
	Notes    []string // for the screen, not the file: deductions left out, and why
}

var (
	panRe     = regexp.MustCompile(`^[A-Z]{5}[0-9]{4}[A-Z]$`)
	tanRe     = regexp.MustCompile(`^[A-Z]{4}[0-9]{5}[A-Z]$`)
	pinRe     = regexp.MustCompile(`^[1-9][0-9]{5}$`)
	emailRe   = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)
	phoneRe   = regexp.MustCompile(`^[0-9]{6,10}$`)
	stateRe   = regexp.MustCompile(`^[0-9]{2}$`)
	bsrRe     = regexp.MustCompile(`^[0-9]{7}$`)
	serialRe  = regexp.MustCompile(`^[0-9]{1,5}$`)
	unsafeTxt = regexp.MustCompile(`[\^\r\n]`)
)

// Problems lists what stops the file from being built: missing or invalid details, never
// filled in by guessing.
func (s Statement) Problems() []string {
	var p []string
	d := s.Deductor
	need := func(ok bool, what string) {
		if !ok {
			p = append(p, what)
		}
	}
	need(d.Name != "", "the deductor's name")
	need(tanRe.MatchString(d.TAN), "the deductor's TAN (company details)")
	need(panRe.MatchString(d.PAN), "the deductor's PAN")
	need(d.Type != "", "the deductor type")
	need(strings.TrimSpace(d.Address[0]) != "", "the deductor's address line 1")
	need(stateRe.MatchString(d.State), "the deductor's state")
	need(pinRe.MatchString(d.Pincode), "the deductor's PIN code")
	need(emailRe.MatchString(d.Email), "the deductor's email")
	need(phoneRe.MatchString(d.Phone), "the deductor's phone number (digits only)")
	need(d.RespName != "", "the responsible person's name")
	need(d.RespDesignation != "", "the responsible person's designation")
	need(panRe.MatchString(d.RespPAN), "the responsible person's PAN")
	need(strings.TrimSpace(d.RespAddress) != "", "the responsible person's address")
	need(stateRe.MatchString(d.RespState), "the responsible person's state")
	need(pinRe.MatchString(d.RespPincode), "the responsible person's PIN code")
	need(emailRe.MatchString(d.RespEmail), "the responsible person's email")
	need(phoneRe.MatchString(d.RespPhone), "the responsible person's phone number (digits only)")
	if len(s.Lines) == 0 {
		p = append(p, "a deduction paid by a challan in the quarter (a statement needs at least one)")
	}
	used := map[int64]bool{}
	for _, l := range s.Lines {
		used[l.Payment.VoucherID] = true
		if s.Section(l.Deduction.LedgerGUID) == "" {
			p = append(p, fmt.Sprintf("the section code of the TDS ledger %q", l.Deduction.Ledger))
		}
		if l.Deduction.Amount <= 0 {
			p = append(p, fmt.Sprintf("the amount paid or credited on %s", l.Deduction.Voucher))
		}
	}
	for _, c := range s.Challans {
		if !used[c.Payment.VoucherID] {
			continue
		}
		need(bsrRe.MatchString(c.BSR), "the BSR code of the challan paid by "+c.Payment.Voucher)
		need(serialRe.MatchString(c.Serial), "the serial number of the challan paid by "+c.Payment.Voucher)
		if c.Payment.Amount%100 != 0 || c.Interest%100 != 0 || c.Fee%100 != 0 || c.Others%100 != 0 {
			p = append(p, "whole rupees in the challan paid by "+c.Payment.Voucher)
		}
	}
	return dedupe(p)
}

// Text builds the Form 140 text file: one file header (FH), one batch header (BH), and each
// challan (CD) followed by its deductees (DD), fields separated by "^", lines ended by CR LF, as in
// Protean's file format version 1.1 of 22-07-2026. Call it only when Problems is empty.
func (s Statement) Text() string {
	var b strings.Builder
	line := 0
	write := func(fields []string) {
		line++
		fields[0] = strconv.Itoa(line)
		for i := range fields {
			fields[i] = clean(fields[i])
		}
		b.WriteString(strings.Join(fields, "^"))
		b.WriteString("\r\n")
	}
	used := []Challan{}
	for _, c := range s.Challans {
		for _, l := range s.Lines {
			if l.Payment.VoucherID == c.Payment.VoucherID {
				used = append(used, c)
				break
			}
		}
	}
	d := s.Deductor
	ty := fmt.Sprintf("%d%02d", s.TaxYear, (s.TaxYear+1)%100)
	ay := fmt.Sprintf("%d%02d", s.TaxYear+1, (s.TaxYear+2)%100)

	fh := make([]string, 18)
	fh[1], fh[2], fh[3], fh[4], fh[5], fh[6], fh[7], fh[8], fh[9] = "FH", "NS1", "R", ddmmyyyy(s.Created), "1", "D", d.TAN, "1", "CA Compliance App"
	write(fh)

	var total money.Paise
	for _, c := range used {
		total += c.Payment.Amount + c.Interest + c.Fee + c.Others
	}
	bh := make([]string, 72)
	bh[1], bh[2], bh[3], bh[4] = "BH", "1", strconv.Itoa(len(used)), "140"
	bh[12], bh[14], bh[15], bh[16], bh[17], bh[18] = d.TAN, d.PAN, ay, ty, s.Quarter, d.Name
	bh[19] = "INDIA"
	for i := 0; i < 5; i++ {
		bh[20+i] = d.Address[i]
	}
	bh[25], bh[26], bh[27], bh[28], bh[29] = d.State, d.Pincode, d.Email, "91", d.Phone
	bh[31], bh[32], bh[33], bh[34] = d.Type, d.RespName, d.RespDesignation, d.RespAddress
	bh[39], bh[40], bh[41], bh[42], bh[43], bh[44] = d.RespState, d.RespPincode, d.RespEmail, "INDIA", "91", d.RespPhone
	bh[46], bh[51], bh[58], bh[68] = rupees(total), "N", d.RespPAN, d.GSTIN
	write(bh)

	for ci, c := range used {
		var lines []Allocation
		var deducted money.Paise
		for _, l := range s.Lines {
			if l.Payment.VoucherID == c.Payment.VoucherID {
				lines = append(lines, l)
				deducted += l.Tax
			}
		}
		cd := make([]string, 30)
		cd[1], cd[2], cd[3], cd[4], cd[5] = "CD", "1", strconv.Itoa(ci+1), strconv.Itoa(len(lines)), "N"
		cd[7], cd[8], cd[9], cd[10] = rupees(c.Payment.Amount), rupees(c.Interest), rupees(c.Fee), rupees(c.Others)
		cd[11], cd[12] = rupees(c.Payment.Amount+c.Interest+c.Fee+c.Others), "C"
		cd[14], cd[16], cd[18] = c.BSR, c.Serial, ddmmyyyy(c.Payment.Date)
		cd[20], cd[21], cd[22], cd[23], cd[24] = rupees(deducted), rupees(deducted), "200", rupees(c.Interest), rupees(c.Fee+c.Others)
		write(cd)
		for di, l := range lines {
			dd := make([]string, 45)
			pan := l.Deduction.PAN
			if !panRe.MatchString(pan) {
				pan = "PANNOTAVBL"
			}
			dd[1], dd[2], dd[3], dd[4], dd[5] = "DD", "1", strconv.Itoa(di+1), strconv.Itoa(ci+1), "O"
			dd[7], dd[8], dd[14], dd[17] = pan, l.Deduction.Party, s.Section(l.Deduction.LedgerGUID), "Y"
			dd[18], dd[19], dd[23], dd[24] = ddmmyyyy(l.Deduction.Date), rupees(l.Deduction.Amount), rupees(l.Tax), rupees(l.Tax)
			dd[26], dd[27] = ddmmyyyy(l.Deduction.Date), rate(l.Deduction.Tax, l.Deduction.Amount)
			write(dd)
		}
	}
	return b.String()
}

func ddmmyyyy(t time.Time) string { return t.Format("02012006") }

// rupees writes paise as rupees with two decimals, from the digits.
func rupees(p money.Paise) string {
	sign := ""
	if p < 0 {
		sign, p = "-", -p
	}
	return fmt.Sprintf("%s%d.%02d", sign, int64(p)/100, int64(p)%100)
}

// rate is tax as a percentage of amount with four decimals, worked out in integers and rounded
// half up: 1,000 on 50,000 is "2.0000".
func rate(tax, amount money.Paise) string {
	if amount <= 0 {
		return "0.0000"
	}
	r := (int64(tax)*1000000 + int64(amount)/2) / int64(amount) // percent x 10000
	return fmt.Sprintf("%d.%04d", r/10000, r%10000)
}

func clean(s string) string { return strings.TrimSpace(unsafeTxt.ReplaceAllString(s, " ")) }

func dedupe(items []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, i := range items {
		if !seen[i] {
			seen[i] = true
			out = append(out, i)
		}
	}
	return out
}
