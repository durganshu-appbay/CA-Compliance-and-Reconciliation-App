package documents_test

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/companies"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/documents"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/database/dbtest"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/dbgen"
)

// Invented firms, people, companies and files only.
type fixture struct {
	pool   *pgxpool.Pool
	root   string
	store  *documents.LocalStore
	s      *documents.Service
	u      auth.User
	other  auth.User
	compID int64
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	ctx := context.Background()
	pool := dbtest.New(t)
	a := auth.NewService(pool, time.Hour)
	u, err := a.CreateUser(ctx, "Test Firm", "trainee@example.test", "Test Trainee", auth.RoleTrainee, "a long test password")
	if err != nil {
		t.Fatal(err)
	}
	other, err := a.CreateUser(ctx, "Other Firm", "other@example.test", "Other CA", auth.RoleCA, "a long test password")
	if err != nil {
		t.Fatal(err)
	}
	c, err := companies.NewService(pool).CreateInFirm(ctx, u, "Shree Test Traders Pvt Ltd", "AAACS1234Q", nil)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	store, err := documents.NewLocalStore(root)
	if err != nil {
		t.Fatal(err)
	}
	return fixture{pool: pool, root: root, store: store, s: documents.NewService(pool, store), u: u, other: other, compID: c.ID}
}

// files lists the files stored under the documents folder, as slash paths relative to it.
func (f fixture) files(t *testing.T) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(f.root, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(f.root, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func (f fixture) history(t *testing.T) []dbgen.ListAllCompanyDocumentsRow {
	t.Helper()
	rows, err := dbgen.New(f.pool).ListAllCompanyDocuments(context.Background(), f.compID)
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func (f fixture) audited(t *testing.T, action string) int {
	t.Helper()
	var n int
	if err := f.pool.QueryRow(context.Background(),
		`SELECT count(*) FROM audit_log WHERE entity = 'company_document' AND action = $1`, action).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

var (
	pdf  = []byte("%PDF-1.4\n% invented test file\n1 0 obj << >> endobj\ntrailer << >>\n%%EOF\n")
	png  = append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 32)...)
	jpg  = append([]byte("\xff\xd8\xff\xe0\x00\x10JFIF\x00"), make([]byte, 32)...)
	csv  = []byte("date,amount\n2026-11-01,100\n")
	json = []byte(`{"invented": true, "rows": [1, 2]}`)
	xml  = []byte(`<?xml version="1.0"?><statement><line amount="100"/></statement>`)
)

// xlsx builds a minimal invented workbook: the zip parts every .xlsx has.
func xlsx(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, name := range []string{"[Content_Types].xml", "xl/workbook.xml", "xl/worksheets/sheet1.xml"} {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(`<?xml version="1.0"?><x/>`))
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func read(t *testing.T, rc io.ReadCloser) []byte {
	t.Helper()
	defer func() { _ = rc.Close() }()
	b, err := io.ReadAll(rc)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

var keyRe = regexp.MustCompile(`^firm-[0-9]+/company-[0-9]+/[0-9a-f]{32}$`)

func TestUploadAndDownloadGiveIdenticalBytes(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	cases := []struct {
		name, typ string
		data      []byte
	}{
		{"pan.pdf", "application/pdf", pdf},
		{"pan.PNG", "image/png", png},
		{"pan.jpeg", "image/jpeg", jpg},
		{"ledger.xlsx", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", xlsx(t)},
		{"ledger.csv", "text/csv", csv},
		{"ledger.json", "application/json", json},
		{"ledger.xml", "application/xml", xml},
		{"form26as.txt", "text/plain", csv},
	}
	for _, c := range cases {
		got, err := f.s.Upload(ctx, f.u, f.compID, "PAN", "", c.name, c.data)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got.Name != c.name || got.Type != c.typ || got.Size != int64(len(c.data)) || got.UploadedBy != "Test Trainee" {
			t.Errorf("%s: uploaded %+v", c.name, got)
		}
		meta, rc, err := f.s.Open(ctx, f.u, f.compID, got.ID)
		if err != nil {
			t.Fatalf("%s: open: %v", c.name, err)
		}
		if b := read(t, rc); !bytes.Equal(b, c.data) || meta.Name != c.name || meta.Type != c.typ {
			t.Errorf("%s: downloaded %d bytes as %q (%s), want the %d bytes uploaded", c.name, len(b), meta.Name, meta.Type, len(c.data))
		}
	}

	list, err := f.s.List(ctx, f.u, f.compID)
	if err != nil || len(list) != len(cases) {
		t.Fatalf("list: %d files, %v; want %d (a document can hold several files)", len(list), err, len(cases))
	}
	// On disk: random names under the firm and company folders; the original name is not used.
	for _, p := range f.files(t) {
		if !keyRe.MatchString(p) {
			t.Errorf("stored as %q, want firm-N/company-N/<random>", p)
		}
	}
	if up, down := f.audited(t, "upload"), f.audited(t, "download"); up != len(cases) || down != len(cases) {
		t.Errorf("audit: %d uploads, %d downloads; want %d each", up, down, len(cases))
	}
	var leaked int
	if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE entity = 'company_document' AND (old_value::text LIKE '%pan.%' OR new_value::text LIKE '%pan.%')`).Scan(&leaked); err != nil || leaked != 0 {
		t.Errorf("file names in the audit log: %d, %v", leaked, err)
	}
}

func TestAnotherFirmHasNoAccess(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	up, err := f.s.Upload(ctx, f.u, f.compID, "PAN", "", "pan.pdf", pdf)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := f.s.List(ctx, f.other, f.compID); !errors.Is(err, documents.ErrNotFound) {
		t.Errorf("list: %v", err)
	}
	if _, err := f.s.Upload(ctx, f.other, f.compID, "PAN", "", "x.pdf", pdf); !errors.Is(err, documents.ErrNotFound) {
		t.Errorf("upload: %v", err)
	}
	if _, _, err := f.s.Open(ctx, f.other, f.compID, up.ID); !errors.Is(err, documents.ErrNotFound) {
		t.Errorf("open: %v", err)
	}
	if _, err := f.s.Replace(ctx, f.other, f.compID, up.ID, "x.pdf", pdf); !errors.Is(err, documents.ErrNotFound) {
		t.Errorf("replace: %v", err)
	}
	if err := f.s.Remove(ctx, f.other, f.compID, up.ID); !errors.Is(err, documents.ErrNotFound) {
		t.Errorf("remove: %v", err)
	}

	// The other firm's own company does not open this firm's file by its id either.
	oc, err := companies.NewService(f.pool).CreateInFirm(ctx, f.other, "Test Other Traders Pvt Ltd", "AAACO1234Q", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.s.Open(ctx, f.other, oc.ID, up.ID); !errors.Is(err, documents.ErrNotFound) {
		t.Errorf("open through own company: %v", err)
	}
	if len(f.history(t)) != 1 || len(f.files(t)) != 1 {
		t.Error("the other firm's attempts changed something")
	}
}

func TestWrongTypeAndSizeAreRefused(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	cases := map[string][]byte{
		"invoice.pdf":   []byte("MZ\x90\x00 an invented program, not a PDF"),
		"photo.png":     pdf,
		"sheet.xlsx":    []byte("PK\x03\x04 not really a workbook"),
		"data.json":     []byte(`{"unclosed": `),
		"data.xml":      []byte(`<a><b></a>`),
		"data.csv":      []byte("a,b\x00c"),
		"data.txt":      []byte("a^b\x00c"),
		"setup.exe":     pdf,
		"no-extension":  pdf,
		"large.pdf":     append([]byte("%PDF-"), make([]byte, documents.MaxSize)...),
		"empty.pdf":     {},
		"double.pdf.js": pdf,
	}
	for name, data := range cases {
		_, err := f.s.Upload(ctx, f.u, f.compID, "PAN", "", name, data)
		var verr documents.ValidationError
		if !errors.As(err, &verr) || verr["file"] == "" {
			t.Errorf("%s: err = %v, want a message about the file", name, err)
		}
	}
	if n := len(f.history(t)); n != 0 {
		t.Errorf("%d records saved for refused files", n)
	}
	if n := len(f.files(t)); n != 0 {
		t.Errorf("%d files stored for refused uploads", n)
	}

	// The document and period are checked too.
	bad := []struct{ code, period, field string }{
		{"NO_SUCH_DOC", "", "code"},
		{"BANK_STATEMENTS", "", "period"},        // monthly: needs a month
		{"BANK_STATEMENTS", "2026-13", "period"}, // no 13th month
		{"MINUTES", "2026-11", "period"},         // yearly: needs a financial year
		{"MINUTES", "2026-28", "period"},         // 2026-27 is the year after 2026
		{"PAN", "2026-11", "period"},             // once: no period
	}
	for _, b := range bad {
		_, err := f.s.Upload(ctx, f.u, f.compID, b.code, b.period, "x.pdf", pdf)
		var verr documents.ValidationError
		if !errors.As(err, &verr) || verr[b.field] == "" {
			t.Errorf("%s %q: err = %v, want a message about the %s", b.code, b.period, err, b.field)
		}
	}
}

func TestUnsafeFileNamesAreMadeSafe(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	long := strings.Repeat("a", 300) + ".pdf"
	cases := map[string]string{
		"../../secret.pdf":          "secret.pdf",
		`C:\Users\someone\scan.pdf`: "scan.pdf",
		"..\\..\\Windows\\win.pdf":  "win.pdf",
		"bad\x00na\nme.pdf":         "badname.pdf",
		"  spaced name.pdf. ":       "spaced name.pdf",
		long:                        strings.Repeat("a", 251) + ".pdf",
		"report <script>.pdf":       "report <script>.pdf", // kept as text, never used in a path or as HTML
	}
	for in, want := range cases {
		got, err := f.s.Upload(ctx, f.u, f.compID, "PAN", "", in, pdf)
		if err != nil {
			t.Errorf("%q: %v", in, err)
			continue
		}
		if got.Name != want {
			t.Errorf("%q stored as %q, want %q", in, got.Name, want)
		}
	}
	for _, name := range []string{"", "..", "../", "...", "\x00\x01"} {
		if _, err := f.s.Upload(ctx, f.u, f.compID, "PAN", "", name, pdf); err == nil {
			t.Errorf("%q: accepted a file without a name", name)
		}
	}
	for _, p := range f.files(t) {
		if !keyRe.MatchString(p) {
			t.Errorf("stored as %q", p)
		}
	}
}

func TestReplaceAndRemoveKeepHistory(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	first, err := f.s.Upload(ctx, f.u, f.compID, "BANK_STATEMENTS", "2026-11", "nov.pdf", pdf)
	if err != nil {
		t.Fatal(err)
	}
	second, err := f.s.Replace(ctx, f.u, f.compID, first.ID, "nov-corrected.csv", csv)
	if err != nil {
		t.Fatal(err)
	}
	if second.Code != "BANK_STATEMENTS" || second.Period != "2026-11" || second.ID == first.ID {
		t.Errorf("replacement = %+v, want the same document and month as the first file", second)
	}
	list, err := f.s.List(ctx, f.u, f.compID)
	if err != nil || len(list) != 1 || list[0].ID != second.ID {
		t.Fatalf("current files = %+v, %v; want only the replacement", list, err)
	}
	if _, err := f.s.Replace(ctx, f.u, f.compID, first.ID, "again.pdf", pdf); !errors.Is(err, documents.ErrNotFound) {
		t.Errorf("replacing a replaced file: %v", err)
	}

	if err := f.s.Remove(ctx, f.u, f.compID, second.ID); err != nil {
		t.Fatal(err)
	}
	if list, _ := f.s.List(ctx, f.u, f.compID); len(list) != 0 {
		t.Errorf("removed file still listed: %+v", list)
	}
	if _, _, err := f.s.Open(ctx, f.u, f.compID, second.ID); !errors.Is(err, documents.ErrNotFound) {
		t.Errorf("opening a removed file: %v", err)
	}
	if err := f.s.Remove(ctx, f.u, f.compID, second.ID); !errors.Is(err, documents.ErrNotFound) {
		t.Errorf("removing twice: %v", err)
	}

	// The history keeps both records, marked removed, and both files.
	h := f.history(t)
	if len(h) != 2 || !h[0].RemovedAt.Valid || !h[1].RemovedAt.Valid {
		t.Errorf("history = %+v, want two removed records", h)
	}
	if n := len(f.files(t)); n != 2 {
		t.Errorf("%d files on disk, want both kept", n)
	}
	for _, a := range []string{"upload", "replace", "remove"} {
		if f.audited(t, a) != 1 {
			t.Errorf("audit %q: %d entries, want 1", a, f.audited(t, a))
		}
	}
}

func TestMonthlyAndYearlyFilesKeepTheirPeriod(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	for _, u := range []struct{ code, period string }{
		{"BANK_STATEMENTS", "2026-10"}, {"BANK_STATEMENTS", "2026-11"}, {"MINUTES", "2025-26"}, {"PAN", ""},
	} {
		if _, err := f.s.Upload(ctx, f.u, f.compID, u.code, u.period, "x.pdf", pdf); err != nil {
			t.Fatalf("%s %s: %v", u.code, u.period, err)
		}
	}
	list, err := f.s.List(ctx, f.u, f.compID)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for _, l := range list {
		got[l.Code+" "+l.Period]++
	}
	want := map[string]int{"BANK_STATEMENTS 2026-10": 1, "BANK_STATEMENTS 2026-11": 1, "MINUTES 2025-26": 1, "PAN ": 1}
	for k, n := range want {
		if got[k] != n {
			t.Errorf("%q: %d files, want %d (all: %v)", k, got[k], n, got)
		}
	}
}

// failingStore fails Put, or lets it succeed and then cancels the request, so the database
// write that follows fails.
type failingStore struct {
	*documents.LocalStore
	failPut bool
	cancel  context.CancelFunc
}

func (s failingStore) Put(ctx context.Context, key string, data []byte) error {
	if s.failPut {
		return errors.New("invented disk failure")
	}
	err := s.LocalStore.Put(ctx, key, data)
	s.cancel()
	return err
}

func TestFailedUploadsLeaveNothingBehind(t *testing.T) {
	f := newFixture(t)

	// The file cannot be written: no record.
	s := documents.NewService(f.pool, failingStore{LocalStore: f.store, failPut: true})
	if _, err := s.Upload(context.Background(), f.u, f.compID, "PAN", "", "pan.pdf", pdf); err == nil {
		t.Fatal("upload succeeded with a failing store")
	}

	// The file is written but the record cannot be: the file is deleted again.
	ctx, cancel := context.WithCancel(context.Background())
	s = documents.NewService(f.pool, failingStore{LocalStore: f.store, cancel: cancel})
	if _, err := s.Upload(ctx, f.u, f.compID, "PAN", "", "pan.pdf", pdf); err == nil {
		t.Fatal("upload succeeded although the database write was cancelled")
	}
	if n := len(f.history(t)); n != 0 {
		t.Errorf("%d records left behind", n)
	}
	if files := f.files(t); len(files) != 0 {
		t.Errorf("files left behind: %v", files)
	}
}

func TestLocalStoreNeedsAnAbsoluteFolder(t *testing.T) {
	for _, dir := range []string{"", "relative/folder"} {
		if _, err := documents.NewLocalStore(dir); err == nil {
			t.Errorf("%q: accepted", dir)
		}
	}
	dir := filepath.Join(t.TempDir(), "new", "documents")
	if _, err := documents.NewLocalStore(dir); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		t.Errorf("folder not created: %v", err)
	}
}
