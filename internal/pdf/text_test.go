package pdf_test

import (
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/pdf"
	"github.com/CathalByrneGit/taxfold/internal/pdf/pdftest"
)

func TestTextPages(t *testing.T) {
	data := pdftest.Build([]pdftest.Page{{Texts: []pdftest.Text{
		{X: 80, Y: 700, Size: 9, S: "Date"},
		{X: 140, Y: 700, Size: 9, S: "Transaction details"},
		pdftest.RightAligned(380, 700, 9, "Payments - out"),
		{X: 80, Y: 685, Size: 9, S: "05 Jun 2026"},
		{X: 140, Y: 685, Size: 9, S: "POS04JUN EXAMPLE (SHOP)"},
		pdftest.RightAligned(380, 685.4, 9, "1,172.80"), // a hair off the baseline still joins the line
	}}, {Image: pdftest.Sample(8, 8, 1), Encoding: pdftest.JPEG}}, pdftest.Options{})
	pages, err := pdf.TextPages(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 2 || pages[0].Problem != "" || len(pages[1].Lines) != 0 {
		t.Fatalf("pages = %+v", pages)
	}
	ls := pages[0].Lines
	if len(ls) != 2 || ls[0].Text() != "Date Transaction details Payments - out" {
		t.Fatalf("lines = %q / %q", ls[0].Text(), ls[len(ls)-1].Text())
	}
	row := ls[1]
	if row.Text() != "05 Jun 2026 POS04JUN EXAMPLE (SHOP) 1,172.80" {
		t.Fatalf("row = %q", row.Text())
	}
	last := row.Words[len(row.Words)-1]
	if last.Text != "1,172.80" || last.X1 < 379 || last.X1 > 381 {
		t.Fatalf("amount word = %+v (right edge should be at 380)", last)
	}
	for _, bad := range [][]byte{[]byte("not a pdf"), []byte("%PDF-1.4\ngarbage")} {
		if _, err := pdf.TextPages(bad); err == nil {
			t.Errorf("%q: want an error", bad)
		}
	}
}
