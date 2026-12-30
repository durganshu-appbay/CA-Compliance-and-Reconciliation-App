// Package tally reads books from TallyPrime's built-in HTTP server (plan 2.1, 2.2).
//
// The request and reply formats were checked against TallyPrime 7.2 with the invented test
// company; the replies in testdata were recorded from it with tools/tallyrecord. What was
// learnt there:
//   - Tally writes some built-in values with a control character, &#4; ("&#4; Primary",
//     "&#4; Not Applicable"), which XML does not allow. It is removed before reading.
//   - Collections ignore SVFROMDATE and SVTODATE, so dates are filtered with a formula.
//   - In Educational Mode, $$Date reads only the 1st, 2nd and 31st of a month, so every date
//     limit is the 1st of a month: from the 1st of one month to before the 1st of another.
//   - ALLLEDGERENTRIES.LIST holds every ledger line of a voucher, item invoices included.
package tally

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/money"
)

type firmKey struct{}

// WithFirm says which firm a request to Tally is for. In web mode the request goes through that
// firm's Tally connector (package connector); offline, it is not used.
func WithFirm(ctx context.Context, firmID int64) context.Context {
	return context.WithValue(ctx, firmKey{}, firmID)
}

// FirmFrom returns the firm WithFirm set.
func FirmFrom(ctx context.Context) (int64, bool) {
	id, ok := ctx.Value(firmKey{}).(int64)
	return id, ok
}

// ErrUnreachable is returned when Tally does not answer.
var ErrUnreachable = errors.New("tally: TallyPrime is not reachable; open it with its HTTP server on")

// Client talks to one TallyPrime HTTP server (default port 9000).
type Client struct {
	url  string
	http *http.Client
}

func NewClient(url string) *Client {
	return NewClientWithHTTP(url, &http.Client{Timeout: 5 * time.Minute})
}

// NewClientWithHTTP is NewClient with its own HTTP client, such as one that records replies.
func NewClientWithHTTP(url string, hc *http.Client) *Client {
	return &Client{url: url, http: hc}
}

var requestID = regexp.MustCompile(`<ID>([^<]*)</ID>`)

// RecordingName is the file a reply to the request is recorded in, named from its ID:
// "CA Vouchers 20260401 20260501 after 0" is "ca-vouchers-20260401-20260501-after-0.xml".
// An import (a push) is "ca-import.xml".
func RecordingName(request []byte) (string, bool) {
	if bytes.Contains(request, []byte("<TALLYREQUEST>Import Data</TALLYREQUEST>")) {
		return "ca-import.xml", true // a push; the fake replays one answer for every push
	}
	m := requestID.FindSubmatch(request)
	if m == nil {
		return "", false
	}
	return strings.ToLower(strings.ReplaceAll(string(m[1]), " ", "-")) + ".xml", true
}

// request builds a collection export. company is the Tally company to read ("" for the list of
// companies); filter is a TDL formula, or "". The id names the request in recordings, so it
// must say everything that changes the reply.
func request(id, company, typ string, fetch []string, compute, filter string) string {
	var b strings.Builder
	b.WriteString(`<ENVELOPE><HEADER><VERSION>1</VERSION><TALLYREQUEST>Export</TALLYREQUEST>`)
	b.WriteString(`<TYPE>Collection</TYPE><ID>` + esc(id) + `</ID></HEADER><BODY><DESC><STATICVARIABLES>`)
	b.WriteString(`<SVEXPORTFORMAT>$$SysName:XML</SVEXPORTFORMAT>`)
	if company != "" {
		b.WriteString(`<SVCURRENTCOMPANY>` + esc(company) + `</SVCURRENTCOMPANY>`)
	}
	b.WriteString(`</STATICVARIABLES><TDL><TDLMESSAGE><COLLECTION NAME="` + esc(id) + `" ISMODIFY="No">`)
	b.WriteString(`<TYPE>` + typ + `</TYPE><FETCH>` + strings.Join(fetch, ", ") + `</FETCH>`)
	if compute != "" {
		b.WriteString(`<COMPUTE>` + compute + `</COMPUTE>`)
	}
	if filter != "" {
		b.WriteString(`<FILTER>CAFilter</FILTER></COLLECTION><SYSTEM TYPE="Formulae" NAME="CAFilter">` + esc(filter) + `</SYSTEM>`)
	} else {
		b.WriteString(`</COLLECTION>`)
	}
	b.WriteString(`</TDLMESSAGE></TDL></DESC></BODY></ENVELOPE>`)
	return b.String()
}

func esc(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

// envelopeStatus holds the parts of every Tally reply that report failure.
type envelopeStatus struct {
	Status    string   `xml:"HEADER>STATUS"`
	LineError []string `xml:"BODY>DATA>LINEERROR"`
}

func (e envelopeStatus) err() error {
	if len(e.LineError) > 0 {
		return fmt.Errorf("tally: %s", strings.Join(e.LineError, "; "))
	}
	if strings.TrimSpace(e.Status) == "0" {
		return errors.New("tally: the request failed (status 0)")
	}
	return nil
}

func (c *Client) export(ctx context.Context, body string, reply interface{ err() error }) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, strings.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "text/xml")
	res, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, ErrUnreachable) { // the web connector's relay says why
			return errors.Unwrap(err)
		}
		return fmt.Errorf("%w (%s)", ErrUnreachable, c.url)
	}
	defer func() { _ = res.Body.Close() }()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		return fmt.Errorf("tally: read reply: %w", err)
	}
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("tally: HTTP %d", res.StatusCode)
	}
	if err := xml.NewDecoder(bytes.NewReader(clean(data))).Decode(reply); err != nil {
		return fmt.Errorf("tally: reply is not the expected XML: %w", err)
	}
	return reply.err()
}

// badRef matches a character reference to a control character XML 1.0 does not allow.
var badRef = regexp.MustCompile(`&#(0*([0-8]|1[124-9]|2[0-9]|3[01])|x0*([0-8bBcCeEfF]|1[0-9a-fA-F]));`)

// clean removes the control characters Tally writes, as references or raw bytes.
func clean(data []byte) []byte {
	data = badRef.ReplaceAll(data, nil)
	return bytes.Map(func(r rune) rune {
		if r < 0x20 && r != '\t' && r != '\n' && r != '\r' {
			return -1
		}
		return r
	}, data)
}

// text trims a value; Tally pads numbers with a space.
func text(s string) string { return strings.TrimSpace(s) }

// parent turns Tally's "Primary" (the top of the tree) into "".
func parent(s string) string {
	if s = text(s); s == "Primary" {
		return ""
	}
	return s
}

func yes(s string) bool { return strings.EqualFold(text(s), "Yes") }

func number(s string) (int64, error) {
	if s = text(s); s == "" {
		return 0, nil
	}
	return strconv.ParseInt(s, 10, 64)
}

// date reads Tally's YYYYMMDD; an empty value is the zero time.
func date(s string) (time.Time, error) {
	if s = text(s); s == "" {
		return time.Time{}, nil
	}
	return time.Parse("20060102", s)
}

func amount(s string) (money.Paise, error) {
	if s = text(s); s == "" {
		return 0, nil
	}
	return money.Parse(s)
}

// basisPoints reads a percentage such as "18" or "0.25" as basis points (1800, 25).
func basisPoints(s string) (int64, error) {
	p, err := amount(s) // a rate has at most two decimals, like an amount
	return int64(p), err
}

// tallyDate writes a date for a $$Date formula.
func tallyDate(t time.Time) string { return t.Format("20060102") }

// monthStart is the first of t's month: the only kind of date limit Tally reads everywhere.
func monthStart(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
}

// inRange is a formula for from <= $Date < to; both must be the 1st of a month.
func inRange(from, to time.Time) string {
	return fmt.Sprintf(`NOT $Date < $$Date:"%s" AND $Date < $$Date:"%s"`, tallyDate(from), tallyDate(to))
}
