package documents

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/companies"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/audit"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/dbgen"
)

// ErrNotFound is returned for a company or file the user's firm does not have, or a file that
// was removed. It is the companies error, so the HTTP layer answers 404 for both.
var ErrNotFound = companies.ErrNotFound

// ValidationError maps a field ("code", "period" or "file") to a message for the screen.
type ValidationError map[string]string

func (v ValidationError) Error() string {
	for k, m := range v {
		return "invalid upload: " + k + ": " + m
	}
	return "invalid upload"
}

// FieldErrors lets the HTTP layer show each message next to its field.
func (v ValidationError) FieldErrors() map[string]string { return v }

// File is an uploaded file as the screen shows it. Period is "" for documents without one.
type File struct {
	ID         int64     `json:"id"`
	Code       string    `json:"code"`
	Period     string    `json:"period"`
	Name       string    `json:"name"`
	Type       string    `json:"type"`
	Size       int64     `json:"size"`
	UploadedBy string    `json:"uploadedBy"`
	UploadedAt time.Time `json:"uploadedAt"`
}

type Service struct {
	pool   *pgxpool.Pool
	store  Store
	reader Reader
}

// Reader reads what the app understands of an uploaded file (package portal reads the portal
// downloads). Prepare runs before anything is stored and may refuse the file with a
// ValidationError; it returns nil for documents it does not read. The Reading is saved in the
// transaction that records the file, so a file and what was read from it are stored together.
type Reader interface {
	Prepare(ctx context.Context, u auth.User, companyID int64, f File, data []byte) (Reading, error)
}

// Reading is what a Reader read from one file, ready to be saved.
type Reading interface {
	Save(ctx context.Context, tx pgx.Tx, fileID int64) error
}

// ReadWith sets the Reader used on every upload and replace.
func (s *Service) ReadWith(r Reader) { s.reader = r }

func NewService(pool *pgxpool.Pool, store Store) *Service { return &Service{pool: pool, store: store} }

// List returns the current (not removed) files of one of the firm's companies.
func (s *Service) List(ctx context.Context, u auth.User, companyID int64) ([]File, error) {
	q := dbgen.New(s.pool)
	if err := checkCompany(ctx, q, u, companyID); err != nil {
		return nil, err
	}
	rows, err := q.ListCurrentCompanyDocuments(ctx, companyID)
	if err != nil {
		return nil, err
	}
	out := make([]File, len(rows))
	for i, r := range rows {
		out[i] = File{ID: r.ID, Code: r.DocumentCode, Period: r.Period.String, Name: r.OriginalName, Type: r.FileType,
			Size: r.Size, UploadedBy: r.UploadedByName, UploadedAt: r.UploadedAt.Time}
	}
	return out, nil
}

// Upload stores a new file for a document (and period). The type is checked from the content.
func (s *Service) Upload(ctx context.Context, u auth.User, companyID int64, code, period, name string, data []byte) (File, error) {
	q := dbgen.New(s.pool)
	if err := checkCompany(ctx, q, u, companyID); err != nil {
		return File{}, err
	}
	group, err := q.DocumentGrouping(ctx, code)
	if errors.Is(err, pgx.ErrNoRows) {
		return File{}, ValidationError{"code": "This is not a known document."}
	}
	if err != nil {
		return File{}, err
	}
	if msg := checkPeriod(group, period); msg != "" {
		return File{}, ValidationError{"period": msg}
	}
	f, err := checkFile(name, data)
	if err != nil {
		return File{}, err
	}
	f.Code, f.Period = code, period
	reading, err := s.prepare(ctx, u, companyID, f, data)
	if err != nil {
		return File{}, err
	}
	return s.save(ctx, u, companyID, f, data, nil, reading)
}

// Replace stores a new file in place of a current one: the old record is marked removed (its
// file is kept) and the new one takes its document and period.
func (s *Service) Replace(ctx context.Context, u auth.User, companyID, fileID int64, name string, data []byte) (File, error) {
	q := dbgen.New(s.pool)
	if err := checkCompany(ctx, q, u, companyID); err != nil {
		return File{}, err
	}
	old, err := current(ctx, q, u, companyID, fileID)
	if err != nil {
		return File{}, err
	}
	f, err := checkFile(name, data)
	if err != nil {
		return File{}, err
	}
	f.Code, f.Period = old.DocumentCode, old.Period.String
	reading, err := s.prepare(ctx, u, companyID, f, data)
	if err != nil {
		return File{}, err
	}
	return s.save(ctx, u, companyID, f, data, &old, reading)
}

// Remove marks a current file removed. The file and its record are kept, so the history stays.
func (s *Service) Remove(ctx context.Context, u auth.User, companyID, fileID int64) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		if err := checkCompany(ctx, q, u, companyID); err != nil {
			return err
		}
		old, err := current(ctx, q, u, companyID, fileID)
		if err != nil {
			return err
		}
		n, err := q.RemoveCompanyDocument(ctx, dbgen.RemoveCompanyDocumentParams{ID: fileID, RemovedBy: pgtype.Int8{Int64: u.ID, Valid: true}})
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrNotFound
		}
		return audit.Record(ctx, tx, audit.Entry{FirmID: u.FirmID, UserID: u.ID, Entity: "company_document",
			EntityID: strconv.FormatInt(fileID, 10), Action: "remove", Old: auditOf(old.ID, old.DocumentCode, old.Period.String, old.FileType, old.Size, old.Sha256)})
	})
}

// Open returns a current file and its contents, and records the download in the audit log.
// The caller closes the reader.
func (s *Service) Open(ctx context.Context, u auth.User, companyID, fileID int64) (File, io.ReadCloser, error) {
	q := dbgen.New(s.pool)
	if err := checkCompany(ctx, q, u, companyID); err != nil {
		return File{}, nil, err
	}
	doc, err := current(ctx, q, u, companyID, fileID)
	if err != nil {
		return File{}, nil, err
	}
	rc, err := s.store.Open(ctx, doc.StorageKey)
	if err != nil {
		return File{}, nil, err
	}
	if err := audit.Record(ctx, s.pool, audit.Entry{FirmID: u.FirmID, UserID: u.ID, Entity: "company_document",
		EntityID: strconv.FormatInt(fileID, 10), Action: "download", New: auditOf(doc.ID, doc.DocumentCode, doc.Period.String, doc.FileType, doc.Size, doc.Sha256)}); err != nil {
		_ = rc.Close()
		return File{}, nil, err
	}
	return File{ID: doc.ID, Code: doc.DocumentCode, Period: doc.Period.String, Name: doc.OriginalName, Type: doc.FileType, Size: doc.Size}, rc, nil
}

func (s *Service) prepare(ctx context.Context, u auth.User, companyID int64, f File, data []byte) (Reading, error) {
	if s.reader == nil {
		return nil, nil
	}
	return s.reader.Prepare(ctx, u, companyID, f, data)
}

// checkFile checks the name, size and content of an upload and returns what is known of it.
func checkFile(name string, data []byte) (File, error) {
	safe, ok := safeName(name)
	if !ok {
		return File{}, ValidationError{"file": msgName}
	}
	switch {
	case len(data) == 0:
		return File{}, ValidationError{"file": msgEmpty}
	case len(data) > MaxSize:
		return File{}, ValidationError{"file": msgTooLarge}
	}
	typ, ok := fileType(safe, data)
	if !ok {
		return File{}, ValidationError{"file": msgType}
	}
	return File{Name: safe, Type: typ, Size: int64(len(data))}, nil
}

// save writes the file, then its record (and, for a replace, the old record's removal), what
// was read from it, and the audit entry in one transaction. If the record cannot be saved the file is deleted again, so a
// failed upload leaves nothing behind.
func (s *Service) save(ctx context.Context, u auth.User, companyID int64, f File, data []byte, replaces *dbgen.GetCompanyDocumentRow, reading Reading) (File, error) {
	key, err := newKey(u.FirmID, companyID)
	if err != nil {
		return File{}, err
	}
	if err := s.store.Put(ctx, key, data); err != nil {
		return File{}, err
	}
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := dbgen.New(tx)
		var old any
		if replaces != nil {
			n, err := q.RemoveCompanyDocument(ctx, dbgen.RemoveCompanyDocumentParams{ID: replaces.ID, RemovedBy: pgtype.Int8{Int64: u.ID, Valid: true}})
			if err != nil {
				return err
			}
			if n != 1 {
				return ErrNotFound // removed meanwhile
			}
			old = auditOf(replaces.ID, replaces.DocumentCode, replaces.Period.String, replaces.FileType, replaces.Size, replaces.Sha256)
		}
		row, err := q.CreateCompanyDocument(ctx, dbgen.CreateCompanyDocumentParams{
			FirmID: u.FirmID, CompanyID: companyID, DocumentCode: f.Code,
			Period:       pgtype.Text{String: f.Period, Valid: f.Period != ""},
			OriginalName: f.Name, StorageKey: key, FileType: f.Type, Size: f.Size, Sha256: hash, UploadedBy: u.ID,
		})
		if err != nil {
			return err
		}
		f.ID, f.UploadedAt, f.UploadedBy = row.ID, row.UploadedAt.Time, u.Name
		if reading != nil {
			if err := reading.Save(ctx, tx, row.ID); err != nil {
				return err
			}
		}
		action := "upload"
		if replaces != nil {
			action = "replace"
		}
		return audit.Record(ctx, tx, audit.Entry{FirmID: u.FirmID, UserID: u.ID, Entity: "company_document",
			EntityID: strconv.FormatInt(row.ID, 10), Action: action, Old: old, New: auditOf(row.ID, f.Code, f.Period, f.Type, f.Size, hash)})
	})
	if err != nil {
		// The request may have been cancelled; the clean-up must still run.
		_ = s.store.Delete(context.WithoutCancel(ctx), key)
		return File{}, err
	}
	return f, nil
}

// auditOf is what the audit log records about a file: never its name or contents.
func auditOf(id int64, code, period, typ string, size int64, sha string) map[string]any {
	return map[string]any{"id": id, "code": code, "period": period, "type": typ, "size": size, "sha256": sha}
}

// current returns a file of the company that is not removed, or ErrNotFound.
func current(ctx context.Context, q *dbgen.Queries, u auth.User, companyID, fileID int64) (dbgen.GetCompanyDocumentRow, error) {
	d, err := q.GetCompanyDocument(ctx, dbgen.GetCompanyDocumentParams{ID: fileID, CompanyID: companyID, FirmID: u.FirmID})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && d.RemovedAt.Valid) {
		return dbgen.GetCompanyDocumentRow{}, ErrNotFound
	}
	return d, err
}

func checkCompany(ctx context.Context, q *dbgen.Queries, u auth.User, companyID int64) error {
	ok, err := q.CompanyInFirm(ctx, dbgen.CompanyInFirmParams{ID: companyID, FirmID: u.FirmID})
	if err != nil {
		return err
	}
	if !ok {
		return ErrNotFound
	}
	return nil
}
