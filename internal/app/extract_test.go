package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/pdf/pdftest"
	"github.com/CathalByrneGit/taxfold/internal/store"
)

func scannedPDF(pages int) []byte {
	var ps []pdftest.Page
	for i := 0; i < pages; i++ {
		ps = append(ps, pdftest.Page{Image: pdftest.Sample(60, 80, uint8(30*i)), Encoding: pdftest.JPEG})
	}
	return pdftest.Build(ps, pdftest.Options{ObjectStreams: true})
}

func statementReply(opening, closing any, rows ...map[string]any) string {
	b, _ := json.Marshal(map[string]any{"institution": "Example Bank", "currency": "EUR",
		"opening_balance": opening, "closing_balance": closing, "rows": rows})
	return string(b)
}

func row(page int, date, desc string, amount any) map[string]any {
	return map[string]any{"page": page, "date": date, "description": desc, "amount": amount}
}

func TestExtractStatement(t *testing.T) {
	good := []map[string]any{
		row(1, "2026-03-02", "SALARY EXAMPLE EMPLOYER", "2900.00"),
		row(1, "2026-03-05", "EXAMPLE SUPERMARKET", "-54.20"),
		row(2, "2026-03-31", "CREDIT INTEREST", 1.15), // a JSON number is accepted
	}
	for _, c := range []struct {
		name     string
		reply    string
		ok       bool
		rows     int
		problem  string
		rowProbs int
	}{
		{"reconciles", statementReply("100.00", "2946.95", good...), true, 3, "", 0},
		{"does not add up", statementReply("100.00", "2950.00", good...), false, 3, "do not add up", 0},
		{"no balances", statementReply("", nil, good...), false, 3, "cannot be checked", 0},
		{"bad rows", statementReply("100.00", "2946.95", append(good,
			row(9, "2026-03-31", "X", "1.00"), row(1, "31/03/2026", "Y", "1.00"), row(2, "2026-03-31", "Z", "abc"))...), false, 3, "could not be used", 3},
		{"unreadable line", strings.Replace(statementReply("100.00", "2946.95", good...), `"rows"`, `"unreadable":[{"page":2,"note":"a smudged line"}],"rows"`, 1),
			false, 3, "smudged", 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFakeModel(t)
			f.reply = "```json\n" + c.reply + "\n```"
			a := suggestApp(t, f.srv.URL, true)
			raw := scannedPDF(2)
			prep, err := a.PrepareExtraction("march.pdf", raw)
			if err != nil || prep.Blocked != "" || prep.Pages != 2 || len(f.requests) != 0 {
				t.Fatalf("prepare: %+v, %v", prep, err)
			}
			e, err := a.SendExtraction(context.Background(), "march.pdf", raw)
			if err != nil {
				t.Fatal(err)
			}
			if len(f.requests) != 1 || !strings.Contains(f.requests[0], `"image_url"`) {
				t.Fatal("expected one request carrying the page images")
			}
			if e.OK != c.ok || len(e.Rows) != c.rows || len(e.RowProblems) != c.rowProbs {
				t.Fatalf("ok=%v rows=%d rowProblems=%v problems=%v", e.OK, len(e.Rows), e.RowProblems, e.Problems)
			}
			if c.problem != "" && !strings.Contains(strings.Join(e.Problems, " "), c.problem) {
				t.Fatalf("problems %v lack %q", e.Problems, c.problem)
			}
			calls := a.S.ModelCalls()
			if len(calls) != 1 || calls[0].Purpose != "extract_statement" || calls[0].PromptSHA256 != prep.Prompt.SHA256 || calls[0].FileSHA256 != e.FileSHA256 {
				t.Fatalf("evidence = %+v", calls)
			}
			if _, err := os.Stat(filepath.Join(store.BlobDir(a.Dir), e.FileSHA256)); err != nil {
				t.Fatalf("the PDF must be kept as evidence: %v", err)
			}
			if len(a.S.Files()) != 0 {
				t.Fatal("extraction must not import anything by itself")
			}
			if !c.ok {
				return
			}
			out, err := a.ImportExtraction(e.CSVName, []byte(e.CSV))
			if err != nil {
				t.Fatal(err)
			}
			if out.Result.Profile != "extracted" || out.Result.Verified || len(out.Result.Records) != 3 {
				t.Fatalf("import = %+v", out.Result)
			}
			r := out.Result.Records[2]
			if r.Institution != "Example Bank" || r.Amount.Minor != 115 || !strings.HasPrefix(r.Account, "PDF "+e.FileSHA256[:12]) || !strings.HasSuffix(r.Account, "p.2") {
				t.Fatalf("record = %+v", r)
			}
		})
	}
}

func TestExtractRefusals(t *testing.T) {
	f := newFakeModel(t)
	// A cloud model, even with the opt-in, never receives page images.
	a := suggestApp(t, f.srv.URL, true)
	if err := a.SetModel(model.ModelSettings{Enabled: true, Provider: "openai", Name: "m", Endpoint: "https://api.example.com", CloudProvider: "Example AI"}); err != nil {
		t.Fatal(err)
	}
	e, err := a.PrepareExtraction("s.pdf", scannedPDF(1))
	if err != nil || !strings.Contains(e.Blocked, "cannot be redacted") {
		t.Fatalf("cloud: %+v, %v", e, err)
	}
	if _, err := a.SendExtraction(context.Background(), "s.pdf", scannedPDF(1)); err == nil || len(a.S.ModelCalls()) != 0 {
		t.Fatal("cloud extraction must send and log nothing")
	}
	for _, c := range []struct {
		name string
		data []byte
		want string
	}{
		{"almost no text", pdftest.Build([]pdftest.Page{{Text: "Statement"}}, pdftest.Options{}), "text page"},
		{"not a pdf", []byte("date,amount\n"), "not a PDF"},
		{"too long", scannedPDF(maxExtractPages + 1), "too many"},
		{"unsupported scan", pdftest.Build([]pdftest.Page{{Image: pdftest.Sample(8, 8, 1), Encoding: pdftest.CCITT}}, pdftest.Options{}), "not supported"},
	} {
		if _, err := a.PrepareExtraction("x.pdf", c.data); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want %q", c.name, err, c.want)
		}
	}
	if len(f.requests) != 0 {
		t.Fatal("refusals reached the model")
	}
}
