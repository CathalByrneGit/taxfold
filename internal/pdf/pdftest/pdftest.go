// Package pdftest writes small synthetic PDFs for tests: scanned-style pages
// (one image each), optional text, compressed object streams, form XObjects,
// inherited resources and encryption markers. Never real documents.
package pdftest

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"sort"
	"strings"
)

// Encodings for a page image.
const (
	JPEG          = "jpeg"           // DCTDecode
	FlateRGB      = "flate-rgb"      // FlateDecode, DeviceRGB, no predictor
	FlateGrayPNG  = "flate-gray-png" // FlateDecode, DeviceGray, PNG predictors (Predictor 15)
	FlateThenJPEG = "flate-jpeg"     // [/FlateDecode /DCTDecode]
	CCITT         = "ccitt"          // CCITTFaxDecode: unsupported, to test refusals
)

// Page describes one page.
type Page struct {
	Image    image.Image // nil for a page with no image
	Encoding string
	Text     string // if set, the page also draws this text
	Texts    []Text // positioned text, for statement-like layouts
}

// Text is a string drawn at a position (points from the bottom left) in
// Helvetica. Width gives its advance so callers can right-align numbers.
type Text struct {
	X, Y, Size float64
	S          string
}

// GlyphWidth is the advance of every character in the synthetic font, in
// thousandths of the font size (a fixed width keeps layouts predictable).
const GlyphWidth = 500

// Width is the width of s at size in the synthetic font.
func Width(s string, size float64) float64 {
	return float64(len(s)) * GlyphWidth * size / 1000
}

// RightAligned returns a Text whose right edge is at x.
func RightAligned(x, y, size float64, s string) Text {
	return Text{X: x - Width(s, size), Y: y, Size: size, S: s}
}

func escapePDF(s string) string {
	return strings.NewReplacer(`\`, `\\`, "(", `\(`, ")", `\)`).Replace(s)
}

// fontDict is Helvetica with an explicit width table for printable ASCII.
func fontDict() string {
	ws := make([]string, 95)
	for i := range ws {
		ws[i] = fmt.Sprint(GlyphWidth)
	}
	return "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding /FirstChar 32 /LastChar 126 /Widths [" + strings.Join(ws, " ") + "] >>"
}

// Options change the file's structure.
type Options struct {
	ObjectStreams    bool // put page tree objects in a compressed object stream
	FormXObject      bool // wrap each image in a form XObject
	InheritResources bool // put resources on the page tree, not the pages
	Encrypted        bool // add an /Encrypt entry to the trailer
}

// Sample returns a w x h image with a simple pattern, standing in for a scan.
func Sample(w, h int, shade uint8) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			v := shade
			if (x/8+y/8)%2 == 0 {
				v = 255 - shade
			}
			img.Set(x, y, color.RGBA{v, v / 2, 255 - v, 255})
		}
	}
	return img
}

type writer struct {
	objs map[int][]byte // object number -> body (without "N 0 obj")
	next int
}

func (w *writer) add(body []byte) int {
	w.next++
	w.objs[w.next] = body
	return w.next
}

func deflate(b []byte) []byte {
	var buf bytes.Buffer
	zw := zlib.NewWriter(&buf)
	zw.Write(b)
	zw.Close()
	return buf.Bytes()
}

func streamObj(dict string, data []byte) []byte {
	return []byte(fmt.Sprintf("<< %s /Length %d >>\nstream\n%s\nendstream", dict, len(data), data))
}

func imageObj(img image.Image, enc string) []byte {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	size := fmt.Sprintf("/Type /XObject /Subtype /Image /Width %d /Height %d /BitsPerComponent 8", w, h)
	switch enc {
	case JPEG, FlateThenJPEG:
		var buf bytes.Buffer
		jpeg.Encode(&buf, img, &jpeg.Options{Quality: 80})
		if enc == JPEG {
			return streamObj(size+" /ColorSpace /DeviceRGB /Filter /DCTDecode", buf.Bytes())
		}
		return streamObj(size+" /ColorSpace /DeviceRGB /Filter [/FlateDecode /DCTDecode]", deflate(buf.Bytes()))
	case FlateRGB:
		raw := make([]byte, 0, w*h*3)
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				r, g, bl, _ := img.At(b.Min.X+x, b.Min.Y+y).RGBA()
				raw = append(raw, byte(r>>8), byte(g>>8), byte(bl>>8))
			}
		}
		return streamObj(size+" /ColorSpace /DeviceRGB /Filter /FlateDecode", deflate(raw))
	case FlateGrayPNG:
		raw := make([]byte, 0, (w+1)*h)
		prev := make([]byte, w)
		for y := 0; y < h; y++ {
			row := make([]byte, w)
			for x := 0; x < w; x++ {
				row[x] = color.GrayModel.Convert(img.At(b.Min.X+x, b.Min.Y+y)).(color.Gray).Y
			}
			// PNG "Up" filter on odd rows, "Sub" on even rows, to exercise both.
			if y%2 == 1 {
				raw = append(raw, 2)
				for x := 0; x < w; x++ {
					raw = append(raw, row[x]-prev[x])
				}
			} else {
				raw = append(raw, 1)
				for x := 0; x < w; x++ {
					var left byte
					if x > 0 {
						left = row[x-1]
					}
					raw = append(raw, row[x]-left)
				}
			}
			prev = row
		}
		return streamObj(size+fmt.Sprintf(" /ColorSpace /DeviceGray /Filter /FlateDecode /DecodeParms << /Predictor 15 /Colors 1 /Columns %d >>", w), deflate(raw))
	case CCITT:
		return streamObj(fmt.Sprintf("/Type /XObject /Subtype /Image /Width %d /Height %d /BitsPerComponent 1 /ColorSpace /DeviceGray /Filter /CCITTFaxDecode", w, h), []byte{0, 1, 2, 3})
	}
	panic("pdftest: unknown encoding " + enc)
}

// Build writes a PDF with the given pages.
func Build(pages []Page, o Options) []byte {
	w := &writer{objs: map[int][]byte{}}
	catalog := w.add(nil)
	tree := w.add(nil)
	var kids []string
	var pageNums []int
	var sharedXObj []string
	for i, p := range pages {
		xobj := ""
		if p.Image != nil {
			img := w.add(imageObj(p.Image, p.Encoding))
			ref := img
			if o.FormXObject {
				ref = w.add(streamObj(fmt.Sprintf("/Type /XObject /Subtype /Form /BBox [0 0 612 792] /Resources << /XObject << /Im0 %d 0 R >> >>", img),
					[]byte("q 612 0 0 792 0 0 cm /Im0 Do Q")))
			}
			xobj = fmt.Sprintf("/Im%d %d 0 R", i, ref)
			sharedXObj = append(sharedXObj, xobj)
		}
		content := ""
		if p.Image != nil {
			content = fmt.Sprintf("q 612 0 0 792 0 0 cm /Im%d Do Q\n", i)
		}
		if p.Text != "" {
			content += fmt.Sprintf("BT /F1 12 Tf 72 720 Td (%s) Tj ET\n", escapePDF(p.Text))
		}
		for _, t := range p.Texts {
			content += fmt.Sprintf("BT /F1 %.1f Tf %.2f %.2f Td (%s) Tj ET\n", t.Size, t.X, t.Y, escapePDF(t.S))
		}
		contents := w.add(streamObj("/Filter /FlateDecode", deflate([]byte(content))))
		res := ""
		if !o.InheritResources {
			res = fmt.Sprintf("/Resources << /XObject << %s >> /Font << /F1 %s >> >>", xobj, fontDict())
		}
		pn := w.add([]byte(fmt.Sprintf("<< /Type /Page /Parent %d 0 R /MediaBox [0 0 612 792] %s /Contents %d 0 R >>", tree, res, contents)))
		pageNums = append(pageNums, pn)
		kids = append(kids, fmt.Sprintf("%d 0 R", pn))
	}
	treeRes := ""
	if o.InheritResources {
		treeRes = fmt.Sprintf("/Resources << /XObject << %s >> >>", strings.Join(sharedXObj, " "))
	}
	w.objs[catalog] = []byte(fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R >>", tree))
	w.objs[tree] = []byte(fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d %s >>", strings.Join(kids, " "), len(pages), treeRes))

	inStream := map[int]bool{}
	if o.ObjectStreams {
		// Catalog, page tree and pages go into one compressed object stream.
		members := append([]int{catalog, tree}, pageNums...)
		var header, body bytes.Buffer
		for _, n := range members {
			fmt.Fprintf(&header, "%d %d ", n, body.Len())
			body.Write(w.objs[n])
			body.WriteByte('\n')
			inStream[n] = true
		}
		first := header.Len()
		data := append(header.Bytes(), body.Bytes()...)
		w.add(streamObj(fmt.Sprintf("/Type /ObjStm /N %d /First %d /Filter /FlateDecode", len(members), first), deflate(data)))
	}

	var out bytes.Buffer
	out.WriteString("%PDF-1.5\n%\xe2\xe3\xcf\xd3\n")
	nums := make([]int, 0, len(w.objs))
	for n := range w.objs {
		nums = append(nums, n)
	}
	sort.Ints(nums)
	offsets := map[int]int{}
	for _, n := range nums {
		if inStream[n] {
			continue
		}
		offsets[n] = out.Len()
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", n, w.objs[n])
	}
	xref := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", w.next+1)
	for n := 1; n <= w.next; n++ {
		fmt.Fprintf(&out, "%010d 00000 n \n", offsets[n])
	}
	enc := ""
	if o.Encrypted {
		enc = " /Encrypt << /Filter /Standard /V 2 >>"
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root %d 0 R%s >>\nstartxref\n%d\n%%%%EOF\n", w.next+1, catalog, enc, xref)
	return out.Bytes()
}
