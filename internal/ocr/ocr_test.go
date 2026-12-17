package ocr

import (
	"reflect"
	"testing"
)

func TestRowsGroupsACrookedPage(t *testing.T) {
	at := func(x, y, w float64, text string) line {
		k := 0.04 // about 2 degrees
		return line{quad{{x, y + k*x}, {x + w, y + k*(x+w)}, {x + w, y + 20 + k*(x+w)}, {x, y + 20 + k*x}}, text}
	}
	got := rows([]line{
		at(1000, 144, 100, "4,133.11"), at(80, 100, 120, "01/03/2026"), at(800, 100, 100, "-558.09"),
		at(1000, 100, 100, "4,205.63"), at(80, 144, 120, "02/03/2026"), at(800, 144, 100, "-72.52"),
	})
	want := [][]string{{"01/03/2026", "-558.09", "4,205.63"}, {"02/03/2026", "-72.52", "4,133.11"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q", got)
	}
}

func TestLineQuads(t *testing.T) {
	const H, W = 40, 100
	seg, dist := make([]float32, H*W), make([]float32, 2*H*W)
	for i := range seg {
		seg[i] = -10
	}
	for x := 10; x < 60; x++ {
		seg[20*W+x], dist[20*W+x], dist[H*W+20*W+x] = 10, 4, 4
	}
	q := lineQuads(seg, dist, H, W, 1, 0.5)
	if len(q) != 1 {
		t.Fatalf("got %d lines", len(q))
	}
	if h := q[0][3].y - q[0][0].y; h < 15.9 || h > 16.1 {
		t.Fatalf("height %v, want 16", h)
	}
}

func TestNotInstalled(t *testing.T) {
	t.Setenv("TAXFOLD_OCR_DIR", t.TempDir())
	if Installed() {
		t.Fatal("an empty folder is not an installed reader")
	}
	if _, err := Open(); err == nil {
		t.Fatal("opened a reader with no files")
	}
}
