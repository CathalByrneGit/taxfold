package pdf_test

import (
	"bytes"
	"image"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/pdf"
	"github.com/CathalByrneGit/taxfold/internal/pdf/pdftest"
)

func decodes(t *testing.T, img pdf.Image) image.Image {
	t.Helper()
	var out image.Image
	var err error
	switch img.MIME {
	case "image/jpeg":
		out, err = jpeg.Decode(bytes.NewReader(img.Data))
	case "image/png":
		out, err = png.Decode(bytes.NewReader(img.Data))
	default:
		t.Fatalf("mime %q", img.MIME)
	}
	if err != nil {
		t.Fatalf("%s does not decode: %v", img.MIME, err)
	}
	return out
}

func TestScannedPages(t *testing.T) {
	src := pdftest.Sample(64, 48, 40)
	for _, c := range []struct {
		name string
		enc  string
		opts pdftest.Options
		mime string
	}{
		{"jpeg", pdftest.JPEG, pdftest.Options{}, "image/jpeg"},
		{"flate rgb", pdftest.FlateRGB, pdftest.Options{}, "image/png"},
		{"flate gray with png predictors", pdftest.FlateGrayPNG, pdftest.Options{}, "image/png"},
		{"flate then jpeg", pdftest.FlateThenJPEG, pdftest.Options{}, "image/jpeg"},
		{"object streams", pdftest.JPEG, pdftest.Options{ObjectStreams: true}, "image/jpeg"},
		{"form xobject", pdftest.JPEG, pdftest.Options{FormXObject: true}, "image/jpeg"},
		{"inherited resources", pdftest.FlateRGB, pdftest.Options{InheritResources: true}, "image/png"},
	} {
		t.Run(c.name, func(t *testing.T) {
			data := pdftest.Build([]pdftest.Page{{Image: src, Encoding: c.enc}, {Image: pdftest.Sample(32, 32, 200), Encoding: c.enc}}, c.opts)
			pages, err := pdf.Pages(data)
			if err != nil {
				t.Fatal(err)
			}
			if len(pages) != 2 || pages[0].Number != 1 || pages[1].Number != 2 {
				t.Fatalf("pages = %+v", pages)
			}
			if c.opts.InheritResources {
				// Both images are shared by both pages through the tree.
				if len(pages[0].Images) != 2 {
					t.Fatalf("inherited: %d images", len(pages[0].Images))
				}
				return
			}
			img := pages[0].Images
			if len(img) != 1 || img[0].MIME != c.mime || img[0].Width != 64 || img[0].Height != 48 || pages[0].HasText {
				t.Fatalf("page 1 = %+v", pages[0])
			}
			got := decodes(t, img[0])
			if got.Bounds().Dx() != 64 || got.Bounds().Dy() != 48 {
				t.Fatalf("decoded size %v", got.Bounds())
			}
		})
	}
}

func TestLosslessPixels(t *testing.T) {
	src := pdftest.Sample(16, 8, 90)
	for _, enc := range []string{pdftest.FlateRGB, pdftest.FlateGrayPNG} {
		pages, err := pdf.Pages(pdftest.Build([]pdftest.Page{{Image: src, Encoding: enc}}, pdftest.Options{}))
		if err != nil {
			t.Fatal(err)
		}
		got := decodes(t, pages[0].Images[0])
		for y := 0; y < 8; y++ {
			for x := 0; x < 16; x++ {
				wr, wg, wb, _ := src.At(x, y).RGBA()
				gr, gg, gb, _ := got.At(x, y).RGBA()
				if enc == pdftest.FlateGrayPNG {
					// compare as grey
					want := (19595*wr + 38470*wg + 7471*wb + 1<<15) >> 24
					if g := gr >> 8; g != want {
						t.Fatalf("%s pixel (%d,%d) = %d, want %d", enc, x, y, g, want)
					}
					continue
				}
				if wr>>8 != gr>>8 || wg>>8 != gg>>8 || wb>>8 != gb>>8 {
					t.Fatalf("%s pixel (%d,%d) differs", enc, x, y)
				}
			}
		}
	}
}

func TestTextAndUnsupported(t *testing.T) {
	data := pdftest.Build([]pdftest.Page{
		{Image: pdftest.Sample(20, 20, 10), Encoding: pdftest.JPEG, Text: "Statement (page 1)"},
		{Text: "Only text here"},
		{Image: pdftest.Sample(20, 20, 10), Encoding: pdftest.CCITT},
	}, pdftest.Options{ObjectStreams: true})
	pages, err := pdf.Pages(data)
	if err != nil {
		t.Fatal(err)
	}
	if !pages[0].HasText || len(pages[0].Images) != 1 {
		t.Errorf("page 1 (scan with OCR text) = %+v", pages[0])
	}
	if !pages[1].HasText || len(pages[1].Images) != 0 {
		t.Errorf("page 2 (text only) = %+v", pages[1])
	}
	if len(pages[2].Images) != 0 || len(pages[2].Skipped) != 1 || !strings.Contains(pages[2].Skipped[0], "not supported") {
		t.Errorf("page 3 (CCITT) = %+v", pages[2])
	}
}

func TestRejects(t *testing.T) {
	for _, c := range []struct {
		name string
		data []byte
		want string
	}{
		{"not a pdf", []byte("date,amount\n"), "not a PDF"},
		{"empty pdf", []byte("%PDF-1.4\n%%EOF\n"), "no objects"},
		{"encrypted", pdftest.Build([]pdftest.Page{{Image: pdftest.Sample(8, 8, 1), Encoding: pdftest.JPEG}}, pdftest.Options{Encrypted: true}), "encrypted"},
		{"truncated", pdftest.Build([]pdftest.Page{{Image: pdftest.Sample(8, 8, 1), Encoding: pdftest.JPEG}}, pdftest.Options{})[:200], ""},
	} {
		_, err := pdf.Pages(c.data)
		if err == nil {
			t.Errorf("%s: no error", c.name)
			continue
		}
		if c.want != "" && !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want %q", c.name, err, c.want)
		}
	}
}

func TestObjHeaderInsideImageDataIgnored(t *testing.T) {
	// A stream whose bytes contain "9 0 obj" must not define object 9.
	data := pdftest.Build([]pdftest.Page{{Image: pdftest.Sample(8, 8, 1), Encoding: pdftest.JPEG}}, pdftest.Options{})
	i := bytes.Index(data, []byte("stream\n")) + len("stream\n")
	tampered := append(append(append([]byte{}, data[:i]...), []byte("1 0 obj << /Type /Bogus >> endobj ")...), data[i:]...)
	// Lengths no longer match, so the reader falls back to "endstream" for that stream.
	if _, err := pdf.Pages(tampered); err != nil {
		t.Fatalf("decoy object inside a stream broke parsing: %v", err)
	}
}
