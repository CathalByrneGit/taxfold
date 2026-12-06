package ingest

import (
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/pdf/pdftest"
)

var updatePDF = flag.Bool("update-pdf", false, "rewrite testdata/boi_statement_2026.pdf")

// boiLine is one synthetic statement line: date (or ""), details, and the
// out, in and balance cells (or "").
type boiLine struct{ date, details, out, in, bal string }

// Column positions follow Bank of Ireland's layout; every value is made up.
const (
	boiDateX, boiDetailsX           = 79.2, 143.8
	boiOutR, boiInR, boiBalR, boiSz = 382.4, 467.3, 541.4, 9.0
)

func boiPage(lines []boiLine, subtotal string) pdftest.Page {
	y := 700.0
	ts := []pdftest.Text{
		{X: 300, Y: 760, Size: 12, S: "Your Current Account Statement"},
		{X: boiDateX, Y: y, Size: boiSz, S: "Date"},
		{X: boiDetailsX, Y: y, Size: boiSz, S: "Transaction details"},
		pdftest.RightAligned(boiOutR, y, boiSz, "Payments - out"),
		pdftest.RightAligned(boiInR, y, boiSz, "Payments - in"),
		pdftest.RightAligned(boiBalR, y, boiSz, "Balance"),
	}
	for _, l := range lines {
		y -= 18
		if l.date != "" {
			ts = append(ts, pdftest.Text{X: boiDateX, Y: y, Size: boiSz, S: l.date})
		}
		ts = append(ts, pdftest.Text{X: boiDetailsX, Y: y, Size: boiSz, S: l.details})
		for _, c := range []struct {
			r float64
			s string
		}{{boiOutR, l.out}, {boiInR, l.in}, {boiBalR, l.bal}} {
			if c.s != "" {
				ts = append(ts, pdftest.RightAligned(c.r, y, boiSz, c.s))
			}
		}
	}
	if subtotal != "" {
		ts = append(ts, pdftest.RightAligned(504, y-30, boiSz, "SUBTOTAL:"), pdftest.RightAligned(boiBalR+2, y-30, boiSz, subtotal))
	}
	ts = append(ts, pdftest.Text{X: 60, Y: 40, Size: 6, S: "Bank of Ireland - synthetic statement for tests"},
		pdftest.Text{X: 480, Y: 60, Size: 9, S: "Page 1 of 3"})
	return pdftest.Page{Texts: ts}
}

func syntheticBOI(p1, p2 []boiLine, sub1 string) []byte {
	return pdftest.Build([]pdftest.Page{
		boiPage(p1, sub1),
		boiPage(p2, ""),
		{Texts: []pdftest.Text{{X: 80, Y: 700, Size: 10, S: "Deposit Guarantee Scheme - Depositor Information Sheet"},
			{X: 80, Y: 680, Size: 10, S: "Limit of protection: 100,000.00 per depositor"}}},
	}, pdftest.Options{})
}

var boiP1 = []boiLine{
	{"01 Mar 2026", "BALANCE FORWARD", "", "", "1,000.00"},
	{"02 Mar 2026", "POSC01MAR EXAMPLE CAFE", "4.50", "", ""},
	{"", "NEPOSCHGUSD 000001.09", "1.09", "", ""},
	{"", "POS01MAR EXAMPLE BOOKS", "12.00", "", "982.41"},
	{"05 Mar 2026", "EXAMPLE EMPLOYER SALARY", "", "2,500.00", "3,482.41"},
	{"06 Mar 2026", "FEE: MAINTAINING ACC", "6.00", "", "3,476.41"},
}

var boiP2 = []boiLine{
	{"06 Mar 2026", "BALANCE FORWARD", "", "", "3,476.41"},
	{"09 Mar 2026", "Refund for 2026030 SP", "", "0.10", ""},
	{"", "EXAMPLE ENERGY SEPA DD", "61.20", "", "3,415.31"},
}

func TestBOIStatementPDF(t *testing.T) {
	res, err := Parse(syntheticBOI(boiP1, boiP2, "3,476.41"), "")
	if err != nil {
		t.Fatal(err)
	}
	if res.Profile != "boi-pdf" || !res.Verified || len(res.Records) != 7 || len(res.Trades) != 0 {
		t.Fatalf("result = %+v", res)
	}
	want := []struct {
		date, desc, page string
		minor            int64
	}{
		{"2026-03-02", "POSC01MAR EXAMPLE CAFE", "PDF p.1", -450},
		{"2026-03-02", "NEPOSCHGUSD 000001.09", "PDF p.1", -109}, // the number in the details is not an amount
		{"2026-03-02", "POS01MAR EXAMPLE BOOKS", "PDF p.1", -1200},
		{"2026-03-05", "EXAMPLE EMPLOYER SALARY", "PDF p.1", 250000},
		{"2026-03-06", "FEE: MAINTAINING ACC", "PDF p.1", -600},
		{"2026-03-09", "Refund for 2026030 SP", "PDF p.2", 10},
		{"2026-03-09", "EXAMPLE ENERGY SEPA DD", "PDF p.2", -6120}, // date carried from the line above
	}
	for i, w := range want {
		r := res.Records[i]
		if r.Date != w.date || r.Description != w.desc || r.Account != w.page || r.Amount.Minor != w.minor || r.Amount.Currency != "EUR" || r.Institution != "Bank of Ireland" {
			t.Errorf("record %d = %s %q %s %v, want %s %q %s %d", i, r.Date, r.Description, r.Account, r.Amount, w.date, w.desc, w.page, w.minor)
		}
	}
}

func TestBOIStatementRefusals(t *testing.T) {
	wrongBal := append([]boiLine{}, boiP1...)
	wrongBal[3].bal = "982.40" // one cent off
	noOpening := boiP1[1:]
	badForward := append([]boiLine{}, boiP2...)
	badForward[0].bal = "3,476.42"
	for _, c := range []struct {
		name string
		data []byte
		want string
	}{
		{"printed balance off by a cent", syntheticBOI(wrongBal, boiP2, ""), "does not match the running total"},
		{"subtotal off", syntheticBOI(boiP1, boiP2, "3,476.40"), "subtotal"},
		{"carried balance off", syntheticBOI(boiP1, badForward, ""), "carried balance"},
		{"no opening balance", syntheticBOI(noOpening, boiP2, ""), "before any opening balance"},
		{"scanned", pdftest.Build([]pdftest.Page{{Image: pdftest.Sample(8, 8, 1), Encoding: pdftest.JPEG}}, pdftest.Options{}), "looks like a scan"},
		{"unknown layout", pdftest.Build([]pdftest.Page{{Text: "Some other bank statement"}}, pdftest.Options{}), "does not know this PDF's layout"},
	} {
		_, err := Parse(c.data, "")
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want %q", c.name, err, c.want)
		}
	}
	if _, err := Parse([]byte("a,b\n1,2\n"), "boi-pdf"); err == nil || !strings.Contains(err.Error(), "not a PDF") {
		t.Errorf("forcing the PDF layout on a CSV: %v", err)
	}
	if p := Detect([]string{"date", "transaction details", "payments - out", "payments - in", "balance"}); p != nil && p.Name == "boi-pdf" {
		t.Error("a CSV must never be detected as a PDF layout")
	}
}

// TestBOIFixture keeps testdata/boi_statement_2026.pdf (for trying the CLI)
// reading the same as the synthetic statement above. It compares what taxfold
// reads, not bytes: compressed streams differ between Go versions. Run with
// -update-pdf to rewrite.
func TestBOIFixture(t *testing.T) {
	path := filepath.Join("..", "..", "testdata", "boi_statement_2026.pdf")
	want := syntheticBOI(boiP1, boiP2, "3,476.41")
	if *updatePDF {
		if err := os.WriteFile(path, want, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%s is missing; run go test ./internal/ingest -run TestBOIFixture -update-pdf (%v)", path, err)
	}
	read := func(data []byte) *Result {
		t.Helper()
		res, err := Parse(data, "")
		if err != nil {
			t.Fatal(err)
		}
		res.FileHash = ""
		for i := range res.Records {
			r := &res.Records[i]
			r.FileHash, r.ID = "", r.ID[strings.Index(r.ID, "-"):]
		}
		return res
	}
	if g, w := read(got), read(want); !reflect.DeepEqual(g, w) {
		t.Fatalf("%s is stale; run go test ./internal/ingest -run TestBOIFixture -update-pdf\ngot  %+v\nwant %+v", path, g, w)
	}
}
