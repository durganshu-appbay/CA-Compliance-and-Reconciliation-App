package documents

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"path"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// MaxSize is the largest file accepted: 25 MB.
const MaxSize = 25 << 20

// Messages shown next to the upload.
const (
	msgType     = "This file is not a PDF, JPG, PNG, XLSX, CSV, JSON, XML, TXT or CSI file."
	msgTooLarge = "The file is larger than 25 MB."
	msgEmpty    = "The file is empty."
	msgName     = "The file needs a name."
)

// fileType returns the media type of an allowed file, checked against its content: the
// extension must be allowed and the bytes must be what the extension says. ok is false otherwise.
func fileType(name string, data []byte) (string, bool) {
	switch strings.ToLower(path.Ext(name)) {
	case ".pdf":
		return "application/pdf", bytes.HasPrefix(data, []byte("%PDF-"))
	case ".jpg", ".jpeg":
		return "image/jpeg", http.DetectContentType(data) == "image/jpeg"
	case ".png":
		return "image/png", http.DetectContentType(data) == "image/png"
	case ".xlsx":
		return "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", isXLSX(data)
	case ".csv":
		return "text/csv", isText(data)
	case ".txt", ".csi":
		return "text/plain", isText(data)
	case ".json":
		return "application/json", utf8.Valid(data) && json.Valid(data)
	case ".xml":
		return "application/xml", isText(data) && isXML(data)
	}
	return "", false
}

// isXLSX checks the zip directory for the parts every Excel workbook has; nothing is extracted.
func isXLSX(data []byte) bool {
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return false
	}
	var types, workbook bool
	for _, f := range z.File {
		types = types || f.Name == "[Content_Types].xml"
		workbook = workbook || f.Name == "xl/workbook.xml"
	}
	return types && workbook
}

// isText is true for UTF-8 text without NUL bytes.
func isText(data []byte) bool {
	return utf8.Valid(data) && bytes.IndexByte(data, 0) < 0
}

// isXML is true when data is well-formed XML with at least one element.
func isXML(data []byte) bool {
	d := xml.NewDecoder(bytes.NewReader(data))
	elements := 0
	for {
		t, err := d.Token()
		if errors.Is(err, io.EOF) {
			return elements > 0
		}
		if err != nil {
			return false
		}
		if _, ok := t.(xml.StartElement); ok {
			elements++
		}
	}
}

// safeName keeps the last part of a file name, without folders, control characters or trailing
// dots and spaces, and at most 255 bytes long (keeping the extension). It is only ever stored
// in the database and shown; it is never used in a path. ok is false when nothing is left.
func safeName(name string) (string, bool) {
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == utf8.RuneError {
			return -1
		}
		return r
	}, name)
	name = strings.TrimRight(strings.TrimSpace(name), ". ")
	if name == "" {
		return "", false
	}
	if len(name) > 255 {
		ext := path.Ext(name)
		if len(ext) > 16 {
			ext = ""
		}
		stem := name[:len(name)-len(ext)]
		for len(stem)+len(ext) > 255 {
			_, size := utf8.DecodeLastRuneInString(stem)
			stem = stem[:len(stem)-size]
		}
		name = stem + ext
	}
	return name, true
}

var (
	monthRe = regexp.MustCompile(`^[0-9]{4}-(0[1-9]|1[0-2])$`)
	fyRe    = regexp.MustCompile(`^([0-9]{4})-([0-9]{2})$`)
)

// checkPeriod checks a period against the document's group: "YYYY-MM" for monthly documents, a
// financial year such as "2026-27" for yearly ones, and none for the others. It returns the
// message for the screen, or "" when the period is right.
func checkPeriod(group, period string) string {
	switch group {
	case "monthly":
		if !monthRe.MatchString(period) {
			return "Choose the month this file is for."
		}
	case "yearly":
		m := fyRe.FindStringSubmatch(period)
		if m == nil {
			return "Choose the financial year this file is for."
		}
		start, _ := strconv.Atoi(m[1])
		end, _ := strconv.Atoi(m[2])
		if (start+1)%100 != end {
			return "Choose the financial year this file is for."
		}
	default:
		if period != "" {
			return "This document has no period."
		}
	}
	return ""
}
