// Package ocr reads printed text from a page image with two small models from
// Pleias-OCR (MIT, huggingface.co/PleIAs/Pleias-OCR): one finds the lines of
// text and one reads each line. They run in ONNX Runtime, which is loaded at
// run time if the person has installed it. The image handling is a Go port of
// the parts of Pleias-OCR that a printed bank statement needs.
package ocr

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
)

// Dir is where the reader's files are looked for: ~/models/pdf, or
// $TAXFOLD_OCR_DIR.
func Dir() string {
	if d := os.Getenv("TAXFOLD_OCR_DIR"); d != "" {
		return d
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "models", "pdf")
}

func libName() string {
	if runtime.GOOS == "darwin" {
		return "libonnxruntime.dylib"
	}
	return "libonnxruntime.so"
}

// Installed reports whether every file the reader needs is in Dir.
func Installed() bool {
	d := Dir()
	for _, f := range []string{libName(), "det.onnx", "rec_base.onnx", "vocabs.json"} {
		if st, err := os.Stat(filepath.Join(d, f)); d == "" || err != nil || !st.Mode().IsRegular() {
			return false
		}
	}
	return true
}

// Reader holds the two loaded models. Close it when done.
type Reader struct {
	det, rec *session
	chars    []string
}

var mu sync.Mutex // one reader at a time: a page already uses every core

// Open loads the reader from Dir.
func Open() (*Reader, error) {
	d := Dir()
	if !Installed() {
		return nil, fmt.Errorf("the PDF reader is not installed in %s; see the README", d)
	}
	if err := load(filepath.Join(d, libName())); err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(filepath.Join(d, "vocabs.json"))
	if err != nil {
		return nil, err
	}
	var v struct {
		Base []string `json:"base"`
	}
	if err := json.Unmarshal(raw, &v); err != nil || len(v.Base) == 0 {
		return nil, fmt.Errorf("vocabs.json is not the Pleias-OCR character list")
	}
	det, err := newSession(filepath.Join(d, "det.onnx"))
	if err != nil {
		return nil, err
	}
	rec, err := newSession(filepath.Join(d, "rec_base.onnx"))
	if err != nil {
		det.close()
		return nil, err
	}
	mu.Lock()
	return &Reader{det: det, rec: rec, chars: v.Base}, nil
}

// Close releases the models.
func (r *Reader) Close() {
	r.det.close()
	r.rec.close()
	mu.Unlock()
}

const maxPixels = 60e6

// Page reads one page image (JPEG or PNG) and returns its text as visual
// rows, top to bottom, each row's pieces left to right.
func (r *Reader) Page(ctx context.Context, data []byte) ([][]string, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("read page image: %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || float64(cfg.Width)*float64(cfg.Height) > maxPixels {
		return nil, fmt.Errorf("page image is %dx%d, which is too large", cfg.Width, cfg.Height)
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("read page image: %w", err)
	}
	g := toGray(src)
	quads, err := r.detect(g)
	if err != nil {
		return nil, err
	}
	var lines []line
	for _, q := range quads {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		crop, w := cropLine(g, q)
		if crop == nil {
			continue
		}
		text, err := r.read(crop, w)
		if err != nil {
			return nil, err
		}
		if text != "" {
			lines = append(lines, line{q, text})
		}
	}
	return rows(lines), nil
}

func (r *Reader) read(crop []float32, w int) (string, error) {
	wp := len(crop) / 64
	out, err := r.rec.run([]string{"x", "w"},
		[]tensor{{shape: []int64{1, 1, 64, int64(wp)}, floats: crop}, {shape: []int64{1}, ints: []int64{int64(w)}}},
		[]string{"lg", "ln"}, []bool{false, true})
	if err != nil {
		return "", err
	}
	lg, classes := out[0].floats, int(out[0].shape[2])
	n := min(int(out[1].ints[0]), int(out[0].shape[1]))
	var b strings.Builder
	prev := 0
	for t := 0; t < n; t++ {
		best := 0
		row := lg[t*classes : (t+1)*classes]
		for i, v := range row {
			if v > row[best] {
				best = i
			}
		}
		if best != prev && best > 1 && best-2 < len(r.chars) {
			b.WriteString(r.chars[best-2])
		}
		prev = best
	}
	return strings.TrimSpace(b.String()), nil
}

type point struct{ x, y float64 }

// quad is a text line's corners: top left, top right, bottom right, bottom left.
type quad [4]point

type line struct {
	q    quad
	text string
}

// rows groups lines that sit on the same baseline, allowing for a page that
// is a little crooked.
func rows(lines []line) [][]string {
	if len(lines) == 0 {
		return nil
	}
	var slopes, heights []float64
	for _, l := range lines {
		h := l.q[3].y - l.q[0].y
		heights = append(heights, h)
		if dx := l.q[1].x - l.q[0].x; dx > 4*h {
			slopes = append(slopes, (l.q[1].y-l.q[0].y)/dx)
		}
	}
	k := 0.0
	if len(slopes) > 0 {
		k = median(slopes)
	}
	h := median(heights)
	type placed struct {
		line
		x, y float64
	}
	ps := make([]placed, len(lines))
	for i, l := range lines {
		x := (l.q[0].x + l.q[2].x) / 2
		ps[i] = placed{l, l.q[0].x, (l.q[0].y+l.q[2].y)/2 - k*x}
	}
	sort.Slice(ps, func(i, j int) bool { return ps[i].y < ps[j].y })
	var out [][]string
	for i := 0; i < len(ps); {
		j := i + 1
		for j < len(ps) && ps[j].y-ps[j-1].y < 0.5*h {
			j++
		}
		row := ps[i:j]
		sort.Slice(row, func(a, b int) bool { return row[a].x < row[b].x })
		var cells []string
		for _, p := range row {
			cells = append(cells, p.text)
		}
		out = append(out, cells)
		i = j
	}
	return out
}

func median(v []float64) float64 {
	s := append([]float64(nil), v...)
	sort.Float64s(s)
	if len(s)%2 == 1 {
		return s[len(s)/2]
	}
	return (s[len(s)/2-1] + s[len(s)/2]) / 2
}

func sigmoid(x float32) float64 { return 1 / (1 + math.Exp(-float64(x))) }
