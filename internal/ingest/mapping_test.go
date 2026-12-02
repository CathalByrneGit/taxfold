package ingest

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/model"
)

func readTestdata(t *testing.T, parts ...string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(append([]string{"..", "..", "testdata"}, parts...)...))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func loadMapping(t *testing.T, name string) *Mapping {
	t.Helper()
	m, err := ParseMapping(readTestdata(t, "mappings", name+".json"))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// TestMappingsMatchBuiltins is the AI plan's A2 "done when": each built-in
// cash profile written as a mapping gives the same records on its fixture.
func TestMappingsMatchBuiltins(t *testing.T) {
	for _, c := range []struct{ fixture, builtin, mapping string }{
		{"revolut_2026.csv", "revolut", "revolut-mapped"},
		{"bunq_2026.csv", "bunq", "bunq-mapped"},
		{"raisin_2026.csv", "raisin", "raisin-mapped"},
		{"aib_2026.csv", "aib", "aib-mapped"},
		{"broker_cash_2026.csv", "generic", "generic-mapped"},
	} {
		t.Run(c.builtin, func(t *testing.T) {
			raw := readTestdata(t, c.fixture)
			want, err := Parse(raw, c.builtin)
			if err != nil {
				t.Fatal(err)
			}
			p := loadMapping(t, c.mapping).Profile()
			got, err := Parse(raw, c.mapping, p)
			if err != nil {
				t.Fatal(err)
			}
			if len(want.Records) == 0 || got.Skipped != want.Skipped || len(got.Records) != len(want.Records) {
				t.Fatalf("records %d skipped %d, want %d and %d", len(got.Records), got.Skipped, len(want.Records), want.Skipped)
			}
			for i := range want.Records {
				w, g := want.Records[i], got.Records[i]
				if g.Profile != c.mapping {
					t.Errorf("record %d profile = %q", i, g.Profile)
				}
				g.Profile = w.Profile
				if !reflect.DeepEqual(g, w) {
					t.Errorf("record %d differs\nbuilt-in %+v\nmapping  %+v", i, w, g)
				}
			}
			if got.Verified {
				t.Error("a mapping is never verified")
			}
		})
	}
}

func TestExampleBankMapping(t *testing.T) {
	raw := readTestdata(t, "mappings", "examplebank_2026.csv")
	if _, err := Parse(raw, ""); err == nil {
		t.Fatal("no built-in format should match the example bank")
	}
	m := loadMapping(t, "examplebank")
	res, err := Parse(raw, "", m.Profile())
	if err != nil {
		t.Fatal(err)
	}
	if res.Profile != "examplebank" || res.Institution != "Example Bank" || len(res.Records) != 5 {
		t.Fatalf("result = %+v", res)
	}
	want := []struct {
		date  string
		minor int64
		kind  model.Kind
	}{
		{"2026-01-05", 290000, model.KindUnknown},
		{"2026-01-12", -5420, model.KindUnknown},
		{"2026-03-31", 115, model.KindInterest},
		{"2026-04-14", -30000, model.KindUnknown},
		{"2026-06-30", 140, model.KindInterest}, // empty currency cell falls back to the default
	}
	for i, w := range want {
		r := res.Records[i]
		if r.Date != w.date || r.Amount.Minor != w.minor || r.Amount.Currency != "EUR" || r.Kind != w.kind {
			t.Errorf("record %d = %s %v %s, want %s %d %s", i, r.Date, r.Amount, r.Kind, w.date, w.minor, w.kind)
		}
		if !strings.HasSuffix(r.Account, "0001") || strings.Contains(r.Account, "EXMP") {
			t.Errorf("account not redacted: %q", r.Account)
		}
	}
}

func TestParseMappingRejects(t *testing.T) {
	base := `"institution": "X", "headers": ["d", "a"], "date": {"column": "d", "formats": ["DD/MM/YYYY"]},
		"amount": {"column": "a"}, "currency": {"default": "EUR"}, "description": ["a"]`
	ok := `{"name": "x-bank", ` + base + `}`
	if _, err := ParseMapping([]byte(ok)); err != nil {
		t.Fatalf("valid mapping rejected: %v", err)
	}
	for _, c := range []struct{ name, json, want string }{
		{"bad name", `{"name": "X Bank", ` + base + `}`, "name must be"},
		{"built-in name", `{"name": "revolut", ` + base + `}`, "built-in"},
		{"unknown field", `{"name": "x-bank", "colour": "red", ` + base + `}`, "unknown field"},
		{"trailing data", ok + ` {}`, "extra data"},
		{"no institution", strings.Replace(ok, `"institution": "X"`, `"institution": " "`, 1), "institution"},
		{"date column not in headers", strings.Replace(ok, `"column": "d"`, `"column": "when"`, 1), "must also be listed in headers"},
		{"no date formats", strings.Replace(ok, `["DD/MM/YYYY"]`, `[]`, 1), "date.formats"},
		{"bad date token", strings.Replace(ok, `DD/MM/YYYY`, `dd/mm/yyyy`, 1), "use YYYY"},
		{"two days", strings.Replace(ok, `DD/MM/YYYY`, `DD/DD/YYYY`, 1), "exactly one day"},
		{"column and debit", strings.Replace(ok, `{"column": "a"}`, `{"column": "a", "debit": "a", "credit": "a"}`, 1), "not both"},
		{"debit without credit", strings.Replace(ok, `{"column": "a"}`, `{"debit": "a"}`, 1), "amount.credit"},
		{"no amount", strings.Replace(ok, `{"column": "a"}`, `{}`, 1), "give column, or debit"},
		{"bad currency", strings.Replace(ok, `"EUR"`, `"euro"`, 1), "ISO 4217"},
		{"no currency", strings.Replace(ok, `{"default": "EUR"}`, `{}`, 1), "currency"},
		{"no description", strings.Replace(ok, `["a"]}`, `[]}`, 1), "description"},
		{"bad kind", ok[:len(ok)-1] + `, "kinds": [{"column": "a", "contains": "int", "kind": "salaryish"}]}`, "unknown kind"},
	} {
		_, err := ParseMapping([]byte(c.json))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want it to mention %q", c.name, err, c.want)
		}
	}
}

func TestGoLayout(t *testing.T) {
	for in, want := range map[string]string{
		"DD/MM/YYYY": "02/01/2006", "D/M/YYYY": "2/1/2006", "YYYY-MM-DD": "2006-01-02",
		"D MMM YYYY": "2 Jan 2006", "DD.MM.YYYY": "02.01.2006", "MM/DD/YYYY": "01/02/2006",
	} {
		if got, err := goLayout(in); err != nil || got != want {
			t.Errorf("goLayout(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "YYYY", "DD/MM", "DD/MM/YY", "DD,MM,YYYY", "YYYY-MM-DDTHH"} {
		if _, err := goLayout(bad); err == nil {
			t.Errorf("goLayout(%q) should fail", bad)
		}
	}
}

func TestSignatureAndDetect(t *testing.T) {
	if Signature([]string{"Date", "Amount"}) != Signature([]string{"amount", " date "}) {
		t.Error("signature must ignore order, case and spaces")
	}
	if Signature([]string{"date", "amount"}) == Signature([]string{"date", "amount", "fee"}) {
		t.Error("different columns must differ")
	}
	header, _ := Header(readTestdata(t, "revolut_2026.csv"))
	// Equally specific: the person's own mapping wins the tie.
	same := loadMapping(t, "revolut-mapped").Profile()
	if got := Detect(header, same); got != same {
		t.Fatalf("tie: got %s, want the mapping", got.Name)
	}
	// Less specific: the built-in wins on specificity...
	loose := loadMapping(t, "revolut-mapped")
	loose.Headers = []string{"completed date", "amount", "currency", "state"}
	p := loose.Profile()
	if got := Detect(header, p); got.Name != "revolut" {
		t.Fatalf("less specific mapping: got %s, want the built-in", got.Name)
	}
	// ...unless the mapping was saved for exactly this layout.
	p.Signature = Signature(header)
	if got := Detect(header, p); got != p {
		t.Fatalf("saved mapping: got %s", got.Name)
	}
	if got := Detect(append(header, "extra"), p); got.Name != "revolut" {
		t.Fatalf("different layout must fall back to detection: got %s", got.Name)
	}
}

func TestMissingOptionalColumnWarns(t *testing.T) {
	m := loadMapping(t, "aib-mapped") // reads posted currency, balance and description2/3, which are optional
	raw := []byte("Posted Account,Posted Transactions Date,Description1,Debit Amount,Credit Amount\n1234,05/01/2026,SHOP,10.00,\n")
	res, err := Parse(raw, "", m.Profile())
	if err != nil {
		t.Fatal(err)
	}
	var warned []string
	for _, w := range res.Warnings {
		if strings.Contains(w, "not in this file") {
			warned = append(warned, w)
		}
	}
	if len(warned) != 4 || res.Records[0].Amount.Minor != -1000 || res.Records[0].Amount.Currency != "EUR" {
		t.Fatalf("warnings %v, record %+v", res.Warnings, res.Records[0])
	}
}
