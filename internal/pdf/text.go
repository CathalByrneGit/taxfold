package pdf

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"

	lpdf "github.com/ledongthuc/pdf"
)

// Text extraction uses github.com/ledongthuc/pdf (BSD-3, approved by the
// user 2026-12-02), which yields each glyph with its position. This file
// groups glyphs into words and lines; positions are page geometry in points,
// never money.

// Word is a run of glyphs with no gap between them.
type Word struct {
	Text   string
	X0, X1 float64 // left and right edge
}

// Line is the words sharing a baseline, left to right.
type Line struct {
	Y     float64 // from the bottom of the page
	Words []Word
}

// Text joins a line's words with single spaces.
func (l Line) Text() string {
	parts := make([]string, len(l.Words))
	for i, w := range l.Words {
		parts[i] = w.Text
	}
	return strings.Join(parts, " ")
}

// TextPage is one page's lines, top to bottom. Problem is set when the page
// could not be read; the other pages still are.
type TextPage struct {
	Number  int
	Lines   []Line
	Problem string
}

// TextPages reads the text of every page. A PDF with no text (a scan)
// returns pages with no lines. Malformed files are errors, never panics.
func TextPages(data []byte) (pages []TextPage, err error) {
	if !bytes.HasPrefix(bytes.TrimLeft(data, "\x00\t\r\n "), []byte("%PDF-")) {
		return nil, errors.New("not a PDF file")
	}
	defer func() {
		if r := recover(); r != nil {
			pages, err = nil, fmt.Errorf("the PDF could not be read: %v", r)
		}
	}()
	r, err := lpdf.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "encrypt") {
			return nil, errors.New("the PDF is encrypted; save an unprotected copy and try again")
		}
		return nil, fmt.Errorf("the PDF could not be read: %w", err)
	}
	n := r.NumPage()
	if n > MaxPages {
		return nil, fmt.Errorf("more than %d pages; split the PDF", MaxPages)
	}
	for i := 1; i <= n; i++ {
		pages = append(pages, readPage(r, i))
	}
	return pages, nil
}

// readPage reads one page, turning a panic in the library into a problem
// note so one odd page (a leaflet, an embedded image) does not stop the rest.
func readPage(r *lpdf.Reader, i int) (tp TextPage) {
	tp = TextPage{Number: i, Lines: []Line{}}
	defer func() {
		if rec := recover(); rec != nil {
			tp.Lines, tp.Problem = []Line{}, fmt.Sprintf("page %d could not be read: %v", i, rec)
		}
	}()
	p := r.Page(i)
	if p.V.IsNull() {
		tp.Problem = fmt.Sprintf("page %d is missing", i)
		return tp
	}
	tp.Lines = lines(p.Content().Text)
	return tp
}

// lines groups glyphs into lines by baseline, then into words by gaps.
func lines(glyphs []lpdf.Text) []Line {
	type g struct {
		x, y, w, size float64
		s             string
	}
	var gs []g
	for _, t := range glyphs {
		if strings.TrimSpace(t.S) == "" && t.S != " " {
			continue
		}
		gs = append(gs, g{t.X, t.Y, t.W, math.Max(t.FontSize, 1), t.S})
	}
	// Top to bottom, then left to right.
	sort.SliceStable(gs, func(i, j int) bool {
		if math.Abs(gs[i].y-gs[j].y) > 0.5 {
			return gs[i].y > gs[j].y
		}
		return gs[i].x < gs[j].x
	})
	var out []Line
	for i := 0; i < len(gs); {
		// A line is every glyph within a third of the font size of the first's baseline.
		j := i
		var row []g
		for j < len(gs) && math.Abs(gs[j].y-gs[i].y) <= gs[i].size/3 {
			row = append(row, gs[j])
			j++
		}
		sort.SliceStable(row, func(a, b int) bool { return row[a].x < row[b].x })
		line := Line{Y: gs[i].y}
		var cur *Word
		var prevEnd float64
		for _, c := range row {
			gap := c.x - prevEnd
			if c.s == " " || (cur != nil && gap > c.size*0.25) {
				if cur != nil && strings.TrimSpace(cur.Text) != "" {
					line.Words = append(line.Words, *cur)
				}
				cur = nil
				if c.s == " " {
					prevEnd = c.x + c.w
					continue
				}
			}
			if cur == nil {
				cur = &Word{X0: c.x}
			}
			cur.Text += c.s
			cur.X1 = c.x + c.w
			prevEnd = cur.X1
		}
		if cur != nil && strings.TrimSpace(cur.Text) != "" {
			line.Words = append(line.Words, *cur)
		}
		if len(line.Words) > 0 {
			out = append(out, line)
		}
		i = j
	}
	return out
}
