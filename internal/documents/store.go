// Package documents keeps the files uploaded for a company's required documents (plan 1.6).
// File contents live in a Store, never in PostgreSQL; the company_documents table holds what is
// known about each file.
package documents

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
)

// Store keeps document files by key. All reading and writing of file contents goes through it,
// so encryption or a cloud bucket can be added later without changing the API or the screens.
// Only LocalStore exists now; it stores files unencrypted (development only, see docs/documents.md).
type Store interface {
	// Put stores data under a new key. It either stores all of it or leaves nothing behind.
	Put(ctx context.Context, key string, data []byte) error
	// Open returns the file stored under key.
	Open(ctx context.Context, key string) (io.ReadCloser, error)
	// Delete removes a file; it is used only to undo a Put whose database record failed.
	Delete(ctx context.Context, key string) error
}

// keyRe is the only shape a key may have: firm and company folders, then a random name.
var keyRe = regexp.MustCompile(`^firm-[0-9]+/company-[0-9]+/[0-9a-f]{32}$`)

// newKey returns a random key under the firm's and company's folders. It never contains any part
// of the file's own name.
func newKey(firmID, companyID int64) (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return fmt.Sprintf("firm-%d/company-%d/%s", firmID, companyID, hex.EncodeToString(b)), nil
}

// LocalStore keeps files in a folder on this computer (CA_DOCUMENTS_DIR).
type LocalStore struct{ root string }

// NewLocalStore uses root, creating it if needed. root must be an absolute path; it should be
// outside the repository and readable only by the account that runs the server.
func NewLocalStore(root string) (*LocalStore, error) {
	if root == "" {
		return nil, errors.New("CA_DOCUMENTS_DIR is required: the folder where uploaded documents are kept")
	}
	if !filepath.IsAbs(root) {
		return nil, errors.New("CA_DOCUMENTS_DIR must be an absolute path")
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, fmt.Errorf("documents folder: %w", err)
	}
	return &LocalStore{root: filepath.Clean(root)}, nil
}

func (s *LocalStore) path(key string) (string, error) {
	if !keyRe.MatchString(key) {
		return "", errors.New("documents: invalid storage key")
	}
	return filepath.Join(s.root, filepath.FromSlash(key)), nil
}

// Put writes to a temporary file in the same folder, then renames it into place, so a failed
// write never leaves a partial file under the key.
func (s *LocalStore) Put(_ context.Context, key string, data []byte) error {
	p, err := s.path(key)
	if err != nil {
		return err
	}
	dir := filepath.Dir(p)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if _, err := os.Stat(p); !errors.Is(err, fs.ErrNotExist) {
		return errors.New("documents: storage key already in use")
	}
	f, err := os.CreateTemp(dir, ".upload-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, werr := f.Write(data)
	if werr == nil {
		werr = f.Sync()
	}
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Rename(tmp, p)
	}
	if werr != nil {
		_ = os.Remove(tmp)
		return werr
	}
	return nil
}

func (s *LocalStore) Open(_ context.Context, key string) (io.ReadCloser, error) {
	p, err := s.path(key)
	if err != nil {
		return nil, err
	}
	return os.Open(p)
}

func (s *LocalStore) Delete(_ context.Context, key string) error {
	p, err := s.path(key)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
