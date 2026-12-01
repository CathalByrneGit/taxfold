// Package pdf reads just enough of a PDF to get each page's images, for
// scanned statements, and to tell whether a page also carries text. It does
// not render pages or extract text. Standard library only.
//
// Supported: classic and compressed (object stream) files, page trees with
// inherited resources, image XObjects directly or inside form XObjects, and
// images encoded as JPEG (DCTDecode) or as 8-bit Gray/RGB Flate data (with or
// without PNG predictors), which are re-encoded as PNG. Encrypted files and
// other image encodings (CCITT, JBIG2, JPEG 2000) are reported, not guessed.
package pdf

import (
	"bytes"
	"compress/zlib"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"regexp"
	"sort"
	"strconv"
)

// Limits keep a hostile or broken file from using unbounded memory or time.
const (
	MaxPages        = 50
	maxDecoded      = 64 << 20 // per stream, after decompression
	maxImagePixels  = 40_000_000
	maxResourceHops = 8
)

// Image is one picture on a page, ready to send to a vision model.
type Image struct {
	MIME   string // "image/jpeg" or "image/png"
	Data   []byte
	Width  int
	Height int
}

// Page is one page's images and whether it shows text.
type Page struct {
	Number  int
	Images  []Image
	HasText bool
	Skipped []string // images that could not be read, and why
}

// ref is an indirect reference "N G R".
type ref struct{ num, gen int }

type name string

type stream struct {
	dict  map[string]any
	start int // offset of the raw data in the file (0 inside object streams)
	raw   []byte
}

type doc struct {
	data []byte
	objs map[int]any
}

var objHeader = regexp.MustCompile(`(\d+)\s+(\d+)\s+obj\b`)

// Pages reads the pages of a PDF in order.
func Pages(data []byte) ([]Page, error) {
	if !bytes.HasPrefix(bytes.TrimLeft(data, "\x00\t\r\n "), []byte("%PDF-")) {
		return nil, errors.New("not a PDF file")
	}
	d := &doc{data: data, objs: map[int]any{}}
	d.scanObjects()
	if len(d.objs) == 0 {
		return nil, errors.New("no objects found; the PDF may be damaged")
	}
	if d.encrypted() {
		return nil, errors.New("the PDF is encrypted; save an unprotected copy and try again")
	}
	root := d.catalog()
	if root == nil {
		return nil, errors.New("no document catalog; the PDF may be damaged")
	}
	var pages []Page
	if err := d.walkPages(root["Pages"], map[string]any{}, &pages, 0); err != nil {
		return nil, err
	}
	if len(pages) == 0 {
		return nil, errors.New("the PDF has no pages")
	}
	return pages, nil
}

// scanObjects finds every "N G obj" in file order (later definitions win, as
// in incremental updates) and expands object streams.
func (d *doc) scanObjects() {
	var objStreams []int
	skipUntil := 0 // inside the previous stream's data, "N G obj" is just bytes
	for _, m := range objHeader.FindAllSubmatchIndex(d.data, -1) {
		if m[0] < skipUntil {
			continue
		}
		num, _ := strconv.Atoi(string(d.data[m[2]:m[3]]))
		l := &lexer{data: d.data, pos: m[1]}
		v, err := l.value()
		if err != nil {
			continue
		}
		if dict, ok := v.(map[string]any); ok && l.keyword("stream") {
			s := &stream{dict: dict, start: l.streamStart()}
			end := bytes.Index(d.data[s.start:], []byte("endstream"))
			if end < 0 {
				continue
			}
			s.raw = bytes.TrimRight(d.data[s.start:s.start+end], "\r\n")
			skipUntil = s.start + end
			v = s
			if t, _ := dict["Type"].(name); t == "ObjStm" {
				objStreams = append(objStreams, num)
			}
		}
		d.objs[num] = v
	}
	// Prefer the declared /Length where it resolves, so binary data that
	// happens to contain "endstream" is cut correctly.
	for _, v := range d.objs {
		if s, ok := v.(*stream); ok {
			if n, ok := d.resolve(s.dict["Length"]).(int); ok && n >= 0 && s.start+n <= len(d.data) {
				s.raw = d.data[s.start : s.start+n]
			}
		}
	}
	for _, num := range objStreams {
		d.expandObjStm(d.objs[num].(*stream))
	}
}

func (d *doc) expandObjStm(s *stream) {
	data, err := d.decode(s)
	if err != nil {
		return
	}
	n, _ := d.resolve(s.dict["N"]).(int)
	first, _ := d.resolve(s.dict["First"]).(int)
	if n <= 0 || first <= 0 || first > len(data) {
		return
	}
	hl := &lexer{data: data[:first]}
	for i := 0; i < n; i++ {
		num, err1 := hl.value()
		off, err2 := hl.value()
		ni, ok1 := num.(int)
		oi, ok2 := off.(int)
		if err1 != nil || err2 != nil || !ok1 || !ok2 || first+oi > len(data) {
			return
		}
		if _, exists := d.objs[ni]; exists {
			continue // an object defined directly in the file (a later update) wins
		}
		if v, err := (&lexer{data: data, pos: first + oi}).value(); err == nil {
			d.objs[ni] = v
		}
	}
}

func (d *doc) resolve(v any) any {
	for i := 0; i < maxResourceHops; i++ {
		r, ok := v.(ref)
		if !ok {
			return v
		}
		v = d.objs[r.num]
	}
	return nil
}

func (d *doc) dict(v any) map[string]any {
	switch x := d.resolve(v).(type) {
	case map[string]any:
		return x
	case *stream:
		return x.dict
	}
	return nil
}

func (d *doc) encrypted() bool {
	for _, v := range d.objs {
		if dict := d.dict(v); dict != nil {
			if t, _ := dict["Type"].(name); t == "XRef" && dict["Encrypt"] != nil {
				return true
			}
		}
	}
	// Classic trailers are not objects; look for one that names /Encrypt.
	for _, m := range regexp.MustCompile(`trailer\s*<<`).FindAllIndex(d.data, -1) {
		l := &lexer{data: d.data, pos: m[1] - 2}
		if v, err := l.value(); err == nil {
			if t, ok := v.(map[string]any); ok && t["Encrypt"] != nil {
				return true
			}
		}
	}
	return false
}

func (d *doc) catalog() map[string]any {
	for _, v := range d.objs {
		if dict := d.dict(v); dict != nil {
			if t, _ := dict["Type"].(name); t == "Catalog" {
				return dict
			}
		}
	}
	return nil
}

// walkPages visits the page tree in order, passing inherited resources down.
func (d *doc) walkPages(node any, inherited map[string]any, out *[]Page, depth int) error {
	if depth > 32 {
		return errors.New("page tree too deep")
	}
	n := d.dict(node)
	if n == nil {
		return nil
	}
	res := inherited
	if r := d.dict(n["Resources"]); r != nil {
		res = r
	}
	if t, _ := n["Type"].(name); t == "Pages" || (t == "" && n["Kids"] != nil) {
		kids, _ := d.resolve(n["Kids"]).([]any)
		for _, k := range kids {
			if err := d.walkPages(k, res, out, depth+1); err != nil {
				return err
			}
		}
		return nil
	}
	if len(*out) >= MaxPages {
		return fmt.Errorf("more than %d pages; split the PDF", MaxPages)
	}
	p := Page{Number: len(*out) + 1, Images: []Image{}, Skipped: []string{}}
	d.collectImages(res, &p, 0)
	p.HasText = d.hasText(n["Contents"])
	*out = append(*out, p)
	return nil
}

// collectImages adds the images in a resource dictionary, following form
// XObjects (which have their own resources) a few levels deep.
func (d *doc) collectImages(res map[string]any, p *Page, depth int) {
	if depth > 3 || res == nil {
		return
	}
	xobjs := d.dict(res["XObject"])
	keys := make([]string, 0, len(xobjs))
	for k := range xobjs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		s, ok := d.resolve(xobjs[k]).(*stream)
		if !ok {
			continue
		}
		switch sub, _ := s.dict["Subtype"].(name); sub {
		case "Image":
			img, err := d.image(s)
			if err != nil {
				p.Skipped = append(p.Skipped, fmt.Sprintf("image %s: %v", k, err))
				continue
			}
			p.Images = append(p.Images, img)
		case "Form":
			d.collectImages(d.dict(s.dict["Resources"]), p, depth+1)
		}
	}
}

var textOp = regexp.MustCompile(`\bBT\b[\s\S]*?(?:\bTj\b|\bTJ\b|'|")`)

func (d *doc) hasText(contents any) bool {
	var parts []any
	switch c := d.resolve(contents).(type) {
	case []any:
		parts = c
	case *stream:
		parts = []any{c}
	}
	for _, part := range parts {
		s, ok := d.resolve(part).(*stream)
		if !ok {
			continue
		}
		if data, err := d.decode(s); err == nil && textOp.Match(data) {
			return true
		}
	}
	return false
}

func (d *doc) filters(s *stream) []name {
	switch f := d.resolve(s.dict["Filter"]).(type) {
	case name:
		return []name{f}
	case []any:
		var out []name
		for _, x := range f {
			if n, ok := d.resolve(x).(name); ok {
				out = append(out, n)
			}
		}
		return out
	}
	return nil
}

// decode applies Flate filters; any other filter is an error.
func (d *doc) decode(s *stream) ([]byte, error) {
	data := s.raw
	for _, f := range d.filters(s) {
		if f != "FlateDecode" {
			return nil, fmt.Errorf("filter %s not supported here", f)
		}
		var err error
		if data, err = inflate(data); err != nil {
			return nil, err
		}
	}
	return data, nil
}

func inflate(b []byte) ([]byte, error) {
	r, err := zlib.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, fmt.Errorf("inflate: %w", err)
	}
	defer r.Close()
	out, err := io.ReadAll(io.LimitReader(r, maxDecoded+1))
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, fmt.Errorf("inflate: %w", err)
	}
	if len(out) > maxDecoded {
		return nil, errors.New("stream too large after decompression")
	}
	return out, nil
}

func (d *doc) image(s *stream) (Image, error) {
	w, _ := d.resolve(s.dict["Width"]).(int)
	h, _ := d.resolve(s.dict["Height"]).(int)
	if w <= 0 || h <= 0 || w*h > maxImagePixels {
		return Image{}, fmt.Errorf("unusable size %dx%d", w, h)
	}
	fs := d.filters(s)
	data := s.raw
	// Flate before DCT (a compressed JPEG) is unwrapped first.
	for len(fs) > 1 && fs[0] == "FlateDecode" {
		var err error
		if data, err = inflate(data); err != nil {
			return Image{}, err
		}
		fs = fs[1:]
	}
	switch {
	case len(fs) == 1 && fs[0] == "DCTDecode":
		return Image{MIME: "image/jpeg", Data: data, Width: w, Height: h}, nil
	case len(fs) == 0 || (len(fs) == 1 && fs[0] == "FlateDecode"):
		if len(fs) == 1 {
			var err error
			if data, err = inflate(data); err != nil {
				return Image{}, err
			}
		}
		return d.rawImage(s, data, w, h)
	}
	return Image{}, fmt.Errorf("encoding %v is not supported (scan to JPEG or colour/greyscale PDF instead)", fs)
}

func (d *doc) rawImage(s *stream, data []byte, w, h int) (Image, error) {
	bpc, _ := d.resolve(s.dict["BitsPerComponent"]).(int)
	if bpc != 8 {
		return Image{}, fmt.Errorf("%d bits per component not supported", bpc)
	}
	comps := 0
	switch cs := d.resolve(s.dict["ColorSpace"]).(type) {
	case name:
		switch cs {
		case "DeviceGray", "CalGray":
			comps = 1
		case "DeviceRGB", "CalRGB":
			comps = 3
		}
	case []any:
		if len(cs) > 0 {
			if n, _ := d.resolve(cs[0]).(name); n == "ICCBased" && len(cs) > 1 {
				if st, ok := d.resolve(cs[1]).(*stream); ok {
					if c, _ := d.resolve(st.dict["N"]).(int); c == 1 || c == 3 {
						comps = c
					}
				}
			}
		}
	}
	if comps == 0 {
		return Image{}, errors.New("colour space not supported")
	}
	stride := w * comps
	parms := d.dict(s.dict["DecodeParms"])
	if pred, _ := d.resolve(parms["Predictor"]).(int); pred >= 10 {
		var err error
		if data, err = unpredict(data, stride, comps, h); err != nil {
			return Image{}, err
		}
	} else if pred > 1 {
		return Image{}, fmt.Errorf("predictor %d not supported", pred)
	}
	if len(data) < stride*h {
		return Image{}, errors.New("image data is shorter than its size")
	}
	var img image.Image
	if comps == 1 {
		g := image.NewGray(image.Rect(0, 0, w, h))
		copy(g.Pix, data[:stride*h])
		img = g
	} else {
		rgba := image.NewNRGBA(image.Rect(0, 0, w, h))
		for i := 0; i < w*h; i++ {
			rgba.SetNRGBA(i%w, i/w, color.NRGBA{data[3*i], data[3*i+1], data[3*i+2], 255})
		}
		img = rgba
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return Image{}, err
	}
	return Image{MIME: "image/png", Data: buf.Bytes(), Width: w, Height: h}, nil
}

// unpredict reverses PNG row filters (PDF predictors 10 to 15).
func unpredict(data []byte, stride, bpp, rows int) ([]byte, error) {
	out := make([]byte, 0, stride*rows)
	prev := make([]byte, stride)
	for r := 0; r < rows; r++ {
		off := r * (stride + 1)
		if off+stride+1 > len(data) {
			return nil, errors.New("predicted image data is short")
		}
		ft, row := data[off], append([]byte(nil), data[off+1:off+1+stride]...)
		for i := range row {
			var a, b, c byte
			if i >= bpp {
				a, c = row[i-bpp], prev[i-bpp]
			}
			b = prev[i]
			switch ft {
			case 0:
			case 1:
				row[i] += a
			case 2:
				row[i] += b
			case 3:
				row[i] += byte((int(a) + int(b)) / 2)
			case 4:
				row[i] += paeth(a, b, c)
			default:
				return nil, fmt.Errorf("unknown PNG filter %d", ft)
			}
		}
		out = append(out, row...)
		prev = row
	}
	return out, nil
}

func paeth(a, b, c byte) byte {
	p := int(a) + int(b) - int(c)
	pa, pb, pc := abs(p-int(a)), abs(p-int(b)), abs(p-int(c))
	switch {
	case pa <= pb && pa <= pc:
		return a
	case pb <= pc:
		return b
	}
	return c
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}
