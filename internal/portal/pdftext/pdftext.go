// Package pdftext reads the words of a PDF with their positions, using PDFium compiled to
// WebAssembly (go-pdfium on wazero), so nothing is installed and nothing runs outside Go.
//
// PDFium gets no file system: documents are passed as bytes and nothing is mounted, and its
// output is discarded, so a client's file never reaches a log.
package pdftext

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/references"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/webassembly"
	"github.com/tetratelabs/wazero"
)

// ErrNotPDF is returned for data PDFium cannot open, including password-protected files.
var ErrNotPDF = errors.New("pdftext: the file could not be opened as a PDF")

// MaxPages is the most pages read from one file; portal returns are a few pages long.
const MaxPages = 50

// Word is one word on a page. Positions are in points from the page's bottom-left corner,
// so Top is larger than Bottom.
type Word struct {
	Page                     int
	Text                     string
	Left, Right, Top, Bottom float64
}

// Line is the words that share a baseline, left to right.
type Line struct {
	Page  int
	Words []Word
}

// Text is the line's words joined by single spaces.
func (l Line) Text() string {
	parts := make([]string, len(l.Words))
	for i, w := range l.Words {
		parts[i] = w.Text
	}
	return strings.Join(parts, " ")
}

// Mid is the vertical middle of the line.
func (l Line) Mid() float64 { return (l.Words[0].Top + l.Words[0].Bottom) / 2 }

var (
	once    sync.Once
	pool    pdfium.Pool
	initErr error
)

func instance() (pdfium.Pdfium, error) {
	once.Do(func() {
		pool, initErr = webassembly.Init(webassembly.Config{
			MinIdle: 0, MaxIdle: 1, MaxTotal: 2,
			FSConfig: wazero.NewFSConfig(), // nothing mounted
			Stdout:   io.Discard, Stderr: io.Discard,
		})
	})
	if initErr != nil {
		return nil, fmt.Errorf("pdftext: start PDFium: %w", initErr)
	}
	return pool.GetInstance(30 * time.Second)
}

// Lines returns every line of text in the document, page by page, top to bottom.
func Lines(ctx context.Context, data []byte) ([]Line, error) {
	inst, err := instance()
	if err != nil {
		return nil, err
	}
	defer func() { _ = inst.Close() }()

	doc, err := inst.OpenDocument(&requests.OpenDocument{File: &data})
	if err != nil {
		return nil, ErrNotPDF
	}
	defer func() { _, _ = inst.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: doc.Document}) }()

	count, err := inst.FPDF_GetPageCount(&requests.FPDF_GetPageCount{Document: doc.Document})
	if err != nil {
		return nil, ErrNotPDF
	}
	if count.PageCount > MaxPages {
		return nil, fmt.Errorf("pdftext: the file has %d pages, more than %d", count.PageCount, MaxPages)
	}
	var lines []Line
	for p := 0; p < count.PageCount; p++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		chars, err := pageChars(inst, doc.Document, p)
		if err != nil {
			return nil, fmt.Errorf("pdftext: read page %d: %w", p+1, err)
		}
		lines = append(lines, group(chars)...)
	}
	return lines, nil
}

// pageChars returns the characters of a page with their loose boxes, which span the font's
// full height: every character of a line has the same top and bottom whatever its shape, so
// commas, full stops and letters such as g stay on their line. Rotated characters, such as a
// watermark, are left out.
func pageChars(inst pdfium.Pdfium, doc references.FPDF_DOCUMENT, index int) ([]Word, error) {
	tp, err := inst.FPDFText_LoadPage(&requests.FPDFText_LoadPage{
		Page: requests.Page{ByIndex: &requests.PageByIndex{Document: doc, Index: index}},
	})
	if err != nil {
		return nil, err
	}
	defer func() { _, _ = inst.FPDFText_ClosePage(&requests.FPDFText_ClosePage{TextPage: tp.TextPage}) }()
	count, err := inst.FPDFText_CountChars(&requests.FPDFText_CountChars{TextPage: tp.TextPage})
	if err != nil {
		return nil, err
	}
	var chars []Word
	for i := 0; i < count.Count; i++ {
		u, err := inst.FPDFText_GetUnicode(&requests.FPDFText_GetUnicode{TextPage: tp.TextPage, Index: i})
		if err != nil {
			return nil, err
		}
		r := rune(u.Unicode)
		if u.Unicode == 0 || unicode.IsControl(r) {
			continue
		}
		angle, err := inst.FPDFText_GetCharAngle(&requests.FPDFText_GetCharAngle{TextPage: tp.TextPage, Index: i})
		if err != nil {
			return nil, err
		}
		if a := float64(angle.CharAngle); a > 0.01 && a < 2*math.Pi-0.01 {
			continue
		}
		box, err := inst.FPDFText_GetLooseCharBox(&requests.FPDFText_GetLooseCharBox{TextPage: tp.TextPage, Index: i})
		if err != nil {
			return nil, err
		}
		rc := box.Rect
		chars = append(chars, Word{Page: index + 1, Text: string(r),
			Left: float64(rc.Left), Right: float64(rc.Right), Top: float64(rc.Top), Bottom: float64(rc.Bottom)})
	}
	return chars, nil
}

// group puts characters into words and words into lines. Characters belong to one line when
// their vertical middles are within a quarter of the line's height; a space or a gap wider
// than a fifth of the line's height starts a new word.
func group(chars []Word) []Line {
	type row struct {
		mid, height float64
		chars       []Word
	}
	var rows []*row
	for _, c := range chars {
		h := c.Top - c.Bottom
		mid := (c.Top + c.Bottom) / 2
		var found *row
		for _, r := range rows {
			if math.Abs(r.mid-mid) <= math.Max(r.height, h)/4 {
				found = r
				break
			}
		}
		if found == nil {
			found = &row{mid: mid, height: h}
			rows = append(rows, found)
		}
		found.chars = append(found.chars, c)
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].mid > rows[j].mid })

	var out []Line
	for _, r := range rows {
		sort.SliceStable(r.chars, func(i, j int) bool { return r.chars[i].Left < r.chars[j].Left })
		var words []Word
		var cur *Word
		for _, c := range r.chars {
			if unicode.IsSpace([]rune(c.Text)[0]) {
				cur = nil
				continue
			}
			if cur != nil && c.Left-cur.Right <= r.height/5 {
				cur.Text += c.Text
				cur.Right = c.Right
				continue
			}
			words = append(words, c)
			cur = &words[len(words)-1]
		}
		if len(words) > 0 {
			out = append(out, Line{Page: words[0].Page, Words: words})
		}
	}
	return out
}
