package server

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/documents"
	"github.com/durganshu-appbay/ca-compliance-and-reconciliation-app/internal/platform/auth"
)

// Uploads send the file's bytes as the request body (Content-Type application/octet-stream) and
// its name, percent-encoded, in the X-File-Name header. A plain HTML form on another site can
// send neither, so, like the JSON routes, these cannot be forged across sites.

func (h handlers) listDocumentFiles(w http.ResponseWriter, r *http.Request) {
	id, ok := companyID(w, r)
	if !ok {
		return
	}
	files, err := h.Documents.List(r.Context(), auth.UserFrom(r.Context()), id)
	if err != nil {
		documentError(w, r, err)
		return
	}
	writeJSON(w, files)
}

// uploadDocumentFile stores a file for ?code=...&period=... (period only for monthly and yearly
// documents).
func (h handlers) uploadDocumentFile(w http.ResponseWriter, r *http.Request) {
	id, ok := companyID(w, r)
	if !ok {
		return
	}
	name, data, ok := readUpload(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	f, err := h.Documents.Upload(r.Context(), auth.UserFrom(r.Context()), id, q.Get("code"), q.Get("period"), name, data)
	if err != nil {
		documentError(w, r, err)
		return
	}
	writeJSON(w, f)
}

func (h handlers) replaceDocumentFile(w http.ResponseWriter, r *http.Request) {
	id, fileID, ok := documentIDs(w, r)
	if !ok {
		return
	}
	name, data, ok := readUpload(w, r)
	if !ok {
		return
	}
	f, err := h.Documents.Replace(r.Context(), auth.UserFrom(r.Context()), id, fileID, name, data)
	if err != nil {
		documentError(w, r, err)
		return
	}
	writeJSON(w, f)
}

func (h handlers) removeDocumentFile(w http.ResponseWriter, r *http.Request) {
	id, fileID, ok := documentIDs(w, r)
	if !ok {
		return
	}
	if err := h.Documents.Remove(r.Context(), auth.UserFrom(r.Context()), id, fileID); err != nil {
		documentError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// inline lists the types a browser may show in place ("View"); everything else is downloaded.
var inline = map[string]bool{"application/pdf": true, "image/png": true, "image/jpeg": true}

// documentContent sends a file, shown in the browser for PDFs and images unless ?download=1.
// The type comes from the server's own check of the content, and the browser may not guess another.
func (h handlers) documentContent(w http.ResponseWriter, r *http.Request) {
	id, fileID, ok := documentIDs(w, r)
	if !ok {
		return
	}
	f, rc, err := h.Documents.Open(r.Context(), auth.UserFrom(r.Context()), id, fileID)
	if err != nil {
		documentError(w, r, err)
		return
	}
	defer func() { _ = rc.Close() }()

	disposition := "attachment"
	if inline[f.Type] && r.URL.Query().Get("download") != "1" {
		disposition = "inline"
	}
	cd := mime.FormatMediaType(disposition, map[string]string{"filename": f.Name})
	if cd == "" {
		cd = disposition
	}
	hd := w.Header()
	hd.Set("Content-Type", f.Type)
	hd.Set("Content-Disposition", cd)
	hd.Set("Content-Length", strconv.FormatInt(f.Size, 10))
	hd.Set("X-Content-Type-Options", "nosniff")
	hd.Set("Cache-Control", "private, no-store")
	if f.Type != "application/pdf" {
		// Images and downloads never run anything. (A sandbox would stop the browser's PDF viewer.)
		hd.Set("Content-Security-Policy", "sandbox; default-src 'none'; img-src 'self'")
	}
	_, _ = io.Copy(w, rc)
}

// readUpload reads the file name and at most documents.MaxSize bytes. It answers the request
// itself (and returns ok false) when they are missing or too large.
func readUpload(w http.ResponseWriter, r *http.Request) (string, []byte, bool) {
	if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/octet-stream" {
		http.Error(w, "Content-Type must be application/octet-stream", http.StatusUnsupportedMediaType)
		return "", nil, false
	}
	name, err := url.PathUnescape(r.Header.Get("X-File-Name"))
	if err != nil || name == "" {
		writeUploadError(w, http.StatusBadRequest, "The file needs a name.")
		return "", nil, false
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, documents.MaxSize))
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		writeUploadError(w, http.StatusRequestEntityTooLarge, "The file is larger than 25 MB.")
		return "", nil, false
	}
	if err != nil {
		http.Error(w, "could not read the upload", http.StatusBadRequest)
		return "", nil, false
	}
	return name, data, true
}

func writeUploadError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	writeJSON(w, map[string]any{"errors": map[string]string{"file": msg}})
}

func documentIDs(w http.ResponseWriter, r *http.Request) (int64, int64, bool) {
	id, ok := companyID(w, r)
	if !ok {
		return 0, 0, false
	}
	fileID, err := strconv.ParseInt(chi.URLParam(r, "fileID"), 10, 64)
	if err != nil || fileID <= 0 {
		http.NotFound(w, r)
		return 0, 0, false
	}
	return id, fileID, true
}

// documentError answers with field errors, 404, or 500. The log never holds file names.
func documentError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case writeFieldErrors(w, err):
	case errors.Is(err, documents.ErrNotFound):
		http.NotFound(w, r)
	default:
		serverError(w, r, "documents", err)
	}
}
