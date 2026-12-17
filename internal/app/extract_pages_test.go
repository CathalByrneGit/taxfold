package app

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/pdf/pdftest"
)

func TestParsePages(t *testing.T) {
	for _, c := range []struct {
		spec string
		want []int
	}{{"", []int{1, 2, 3, 4, 5}}, {"2", []int{2}}, {"2-4", []int{2, 3, 4}}, {" 1, 4-5,4 ", []int{1, 4, 5}}, {"0", nil}, {"6", nil}, {"3-1", nil}, {"two", nil}} {
		got, err := parsePages(c.spec, 5)
		if (err != nil) != (c.want == nil) || !reflect.DeepEqual(got, c.want) {
			t.Errorf("parsePages(%q) = %v, %v; want %v", c.spec, got, err, c.want)
		}
	}
}

func TestExtractChosenScannedPages(t *testing.T) {
	a := suggestApp(t, "http://127.0.0.1:1", true)
	e, err := a.PrepareExtraction("year.pdf", scannedPDF(maxExtractPages+1), "2-3")
	if err != nil || e.Pages != 2 || len(e.images) != 2 {
		t.Fatalf("two pages of a long scan: %+v, %v", e, err)
	}
}

func TestExtractTextPages(t *testing.T) {
	var pages []pdftest.Page
	for i := 0; i < 12; i++ {
		pages = append(pages, pdftest.Page{Text: "2026-03-05 EXAMPLE SUPERMARKET GROCERIES AND HOUSEHOLD ITEMS money out 54.20 balance 1045.80 IE29AIBK93115212345678"})
	}
	raw := pdftest.Build(pages, pdftest.Options{})
	f := newFakeModel(t)
	f.reply = statementReply("", "", row(1, "2026-03-05", "EXAMPLE SUPERMARKET", "-54.20"))
	a := suggestApp(t, f.srv.URL, true)
	prep, err := a.PrepareExtraction("long.pdf", raw, "3,7")
	if err != nil || !prep.Text || prep.Pages != 2 || prep.TotalPages != 12 || len(f.requests) != 0 {
		t.Fatalf("prepare: %+v, %v", prep, err)
	}
	if strings.Contains(prep.Prompt.User, "93115212345678") {
		t.Fatalf("IBAN not redacted:\n%s", prep.Prompt.User)
	}
	e, err := a.SendExtraction(context.Background(), "long.pdf", raw, "3,7")
	if err != nil {
		t.Fatal(err)
	}
	if len(f.requests) != 2 || strings.Contains(f.requests[0], "image_url") {
		t.Fatalf("want one text request per page, got %d", len(f.requests))
	}
	if len(e.Rows) != 2 || e.Rows[0].Page != 3 || e.Rows[1].Page != 7 {
		t.Fatalf("rows should carry the page they came from: %+v", e.Rows)
	}
	if e.OK || len(e.Problems) != 0 || !strings.Contains(strings.Join(e.Warnings, " "), "only some pages") {
		t.Fatalf("a partial read is unchecked, not failed: ok=%v problems=%v warnings=%v", e.OK, e.Problems, e.Warnings)
	}
}

func TestSignsFromBalances(t *testing.T) {
	p := func(v int64) *int64 { return &v }
	for _, c := range []struct {
		name               string
		amounts            []int64
		balances           []*int64
		want               []int64
		flipped, unmatched int
	}{
		{"refund read as spending", []int64{-1000, -500, -200}, []*int64{p(9000), p(9500), p(9300)}, []int64{-1000, 500, -200}, 1, 0},
		{"newest first", []int64{-200, -500, -1000}, []*int64{p(9300), p(9500), p(9000)}, []int64{-200, 500, -1000}, 1, 0},
		{"fits neither way", []int64{-1000, -777}, []*int64{p(9000), p(9500)}, []int64{-1000, -777}, 0, 1},
		{"no balances", []int64{-1000, 500}, []*int64{nil, nil}, []int64{-1000, 500}, 0, 0},
	} {
		f, u := signsFromBalances(c.amounts, c.balances)
		if !reflect.DeepEqual(c.amounts, c.want) || f != c.flipped || u != c.unmatched {
			t.Errorf("%s: got %v, %d flipped, %d unmatched", c.name, c.amounts, f, u)
		}
	}
}
