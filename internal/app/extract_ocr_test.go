package app

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/assist"
)

func TestParseStatement(t *testing.T) {
	got := parseStatement([][][]string{{
		{"Example Bank statement"},
		{"Opening balance", "1,000.00"},
		{"Date", "Description", "Amount", "Balance"},
		{"02/03/2026", "Tesco Dublin", "-54.20", "945.80"},
		{"Coffee shop", "-4.10", "941.70"}, // same day, date printed once
		{"5 Mar 2026", "Payroll EXAMPLE LTD", "€2.900,00", "€3.841,70"},
		{"06/03/2026", "Rent", "-1.522.07.", "2.319.63"},    // commas misread as stops
		{"06/03/2026", "Faint minus", "+19.63", "2,300.00"}, // the balance decides the sign later
		{"07/03/2026", "Smudged", "-12.4?"},
		{"Closing balance", "2,319.63"},
		{"Page 1 of 1"},
	}})
	want := []readRow{
		{1, "2026-03-02", "Tesco Dublin", "-54.20", "945.80"},
		{1, "2026-03-02", "Coffee shop", "-4.10", "941.70"},
		{1, "2026-03-05", "Payroll EXAMPLE LTD", "2900.00", "3841.70"},
		{1, "2026-03-06", "Rent", "-1522.07", "2319.63"},
		{1, "2026-03-06", "Faint minus", "19.63", "2300.00"},
	}
	if !reflect.DeepEqual(got.Rows, want) {
		t.Fatalf("rows = %+v", got.Rows)
	}
	if got.Opening != "1000.00" || got.Closing != "2319.63" || got.Currency != "EUR" {
		t.Fatalf("got %+v", got)
	}
	if len(got.Unreadable) != 1 || !strings.Contains(got.Unreadable[0].Note, "Smudged") {
		t.Fatalf("a line that cannot be read must be reported: %+v", got.Unreadable)
	}
}

func TestExtractWithPDFReader(t *testing.T) {
	oldRead, oldInstalled := readPages, readerInstalled
	defer func() { readPages, readerInstalled = oldRead, oldInstalled }()
	readerInstalled = func() bool { return true }
	calls := 0
	readPages = func(_ context.Context, images [][]byte) ([][][]string, error) {
		calls++
		return [][][]string{
			{{"Opening balance", "100.00"}, {"02/03/2026", "Salary", "2,900.00", "3,000.00"}},
			// No minus sign: the running balance says this is money out.
			{{"05/03/2026", "Supermarket", "54.20", "2,945.80"}, {"Closing balance", "2,945.80"}},
		}, nil
	}
	f := newFakeModel(t)
	a := suggestApp(t, f.srv.URL, true)
	set := a.S.Settings()
	set.Model.ReadName = readerPleias
	if err := a.S.UpdateSettings(set); err != nil {
		t.Fatal(err)
	}
	raw := scannedPDF(2)
	prep, err := a.PrepareExtraction("march.pdf", raw)
	if err != nil || prep.Blocked != "" || prep.Provider != readerProvider || calls != 0 {
		t.Fatalf("prepare must read nothing: %+v, %v", prep, err)
	}
	e, err := a.SendExtraction(context.Background(), "march.pdf", raw)
	if err != nil {
		t.Fatal(err)
	}
	if !e.OK || len(e.Rows) != 2 || e.Rows[1].Amount.Minor != -5420 {
		t.Fatalf("ok=%v rows=%+v problems=%v", e.OK, e.Rows, e.Problems)
	}
	if len(f.requests) != 0 || len(a.S.ModelCalls()) != 1 || a.S.ModelCalls()[0].Model != readerModel {
		t.Fatal("the reader must not call the chat model, and its run must be logged")
	}

	readerInstalled = func() bool { return false }
	if prep, _ := a.PrepareExtraction("march.pdf", raw); !strings.Contains(prep.Blocked, "not installed") {
		t.Fatalf("missing reader: %+v", prep)
	}
}

func TestTextPDFWithPleias(t *testing.T) {
	oldRead, oldRender := readPages, renderPages
	defer func() { readPages, renderPages = oldRead, oldRender }()
	readPages = func(context.Context, [][]byte) ([][][]string, error) {
		return [][][]string{{{"02/03/2026", "From the picture", "-54.20", "945.80"}, {"03/03/2026", "Salary", "2,900.00", "3,845.80"}}}, nil
	}
	for _, c := range []struct {
		name     string
		text     [][]string
		renderer error
		rendered bool
		rows     int
		warning  string
	}{
		{"clean text is used as it is", [][]string{{"02/03/2026 Card payment 54.20 945.80"}, {"Original amount USD 60.00 at rate 1.08"}, {"03/03/2026 Salary 2,900.00 3,845.80"}}, nil, false, 2, ""},
		{"text with no transactions is rendered", [][]string{{"the table on this page is a picture"}}, nil, true, 2, "read the pages as images"},
		{"no renderer says what to install", [][]string{{"the table on this page is a picture"}}, errNoRenderer, true, 0, "poppler-utils"},
	} {
		t.Run(c.name, func(t *testing.T) {
			rendered := false
			renderPages = func(context.Context, []byte, []int) ([][]byte, error) {
				rendered = true
				return [][]byte{{1}}, c.renderer
			}
			f := newFakeModel(t)
			a := suggestApp(t, f.srv.URL, true)
			e := &Extraction{Selected: []int{3}, Pages: 1, TotalPages: 5, Text: true, Destination: Destination{Endpoint: "inside taxfold"}, Prompt: &assist.Prompt{SHA256: "abc123"}, textRows: [][][]string{c.text}}
			reply, err := a.readTextPDF(context.Background(), e, nil)
			if err != nil {
				t.Fatal(err)
			}
			if err := a.checkExtraction(e, reply); err != nil {
				t.Fatal(err)
			}
			if rendered != c.rendered || len(e.Rows) != c.rows || !strings.Contains(strings.Join(e.Warnings, " "), c.warning) {
				t.Fatalf("rendered=%v rows=%+v warnings=%v", rendered, e.Rows, e.Warnings)
			}
			if c.rows > 0 && (e.Rows[0].Page != 3 || e.Currency != "EUR") {
				t.Fatalf("rows=%+v currency=%s", e.Rows, e.Currency)
			}
			if len(f.requests) != 0 {
				t.Fatal("the chat model must not be called")
			}
		})
	}
}

func TestLooksLikeTrades(t *testing.T) {
	if !looksLikeTrades([][][]string{{{"Date Symbol Type Quantity Price Side Value Fees Commission"}}}) {
		t.Fatal("a trading statement was not recognised")
	}
	if looksLikeTrades([][][]string{{{"Date Description Money out Money in Balance"}}}) {
		t.Fatal("a bank statement was taken for trades")
	}
}
