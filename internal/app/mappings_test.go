package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/model"
)

func mappingFile(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "mappings", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestMappingWorkflow(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.Now = at("2026-12-01")
	spec, sample := mappingFile(t, "examplebank.json"), mappingFile(t, "examplebank_2026.csv")

	if _, err := a.Import("examplebank_2026.csv", sample, ""); err == nil || !strings.Contains(err.Error(), "mapping") {
		t.Fatalf("before a mapping, import should fail and point to mappings: %v", err)
	}

	res, err := a.TestMapping(spec, "/some/dir/examplebank_2026.csv", sample)
	if err != nil {
		t.Fatal(err)
	}
	if !res.OK || res.Rows != 5 || res.Records != 5 || len(res.Preview) != 5 || res.File != "examplebank_2026.csv" {
		t.Fatalf("test = %+v", res)
	}
	if len(a.Mappings()) != 0 || len(a.S.Files()) != 0 {
		t.Fatal("testing must not store anything")
	}

	// A wrong date format reads no rows: shown as problems, and not saved.
	bad := []byte(strings.Replace(string(spec), `"D MMM YYYY"`, `"DD/MM/YYYY"`, 1))
	res, err = a.TestMapping(bad, "examplebank_2026.csv", sample)
	if err != nil || res.OK || len(res.RowErrors) != 5 || len(res.Problems) == 0 {
		t.Fatalf("bad date format: %+v, %v", res, err)
	}
	if _, err := a.SaveMapping(bad, "examplebank_2026.csv", sample); err == nil || len(a.Mappings()) != 0 {
		t.Fatal("a failing mapping must not be saved")
	}
	if _, err := a.TestMapping([]byte(`{"name": "x"}`), "x.csv", sample); err == nil {
		t.Fatal("an invalid spec is an error, not a test result")
	}

	if _, err := a.SaveMapping(spec, "examplebank_2026.csv", sample); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SaveMapping(spec, "examplebank_2026.csv", sample); err == nil {
		t.Fatal("saving the same name twice must fail")
	}
	ms := a.Mappings()
	if len(ms) != 1 || ms[0].Name != "examplebank" || ms[0].Institution != "Example Bank" || ms[0].Problem != "" {
		t.Fatalf("mappings = %+v", ms)
	}
	found := false
	for _, p := range a.Profiles() {
		found = found || (p.Name == "examplebank" && p.Custom && !p.Verified)
	}
	if !found {
		t.Fatal("saved mapping missing from Profiles")
	}

	out, err := a.Import("examplebank_2026.csv", sample, "")
	if err != nil {
		t.Fatal(err)
	}
	if out.Result.Profile != "examplebank" || len(out.Result.Records) != 5 {
		t.Fatalf("import = %+v", out.Result)
	}
	interest := a.RecordsIn(2026, model.KindInterest)
	if len(interest) != 2 || interest[0].KindBy != "profile" {
		t.Fatalf("interest = %+v", interest)
	}
	// Classification rules still run on what the mapping left unknown.
	if r := a.RecordsIn(2026, model.KindUnknown); len(r) == 5 {
		t.Fatal("rules did not run after a mapped import")
	}

	if err := a.RemoveMapping("examplebank"); err != nil {
		t.Fatal(err)
	}
	if len(a.Mappings()) != 0 || len(a.RecordsIn(2026, "")) != 5 {
		t.Fatal("removing a mapping must keep the records it imported")
	}
}

func TestMappingDateSanity(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.Now = at("2026-12-01")
	spec := []byte(`{"name": "us-bank", "institution": "US", "headers": ["date", "amount", "memo"],
		"date": {"column": "date", "formats": ["DD/MM/YYYY"]}, "amount": {"column": "amount"},
		"currency": {"default": "EUR"}, "description": ["memo"]}`)
	for _, c := range []struct {
		name, csv string
		ok        bool
	}{
		{"sensible", "date,amount,memo\n05/01/2026,1.00,a\n", true},
		{"too old", "date,amount,memo\n05/01/1989,1.00,a\n", false},
		{"too far ahead", "date,amount,memo\n05/01/2028,1.00,a\n", false},
		{"all zero", "date,amount,memo\n05/01/2026,0.00,a\n", false},
		{"missing column", "date,memo\n05/01/2026,a\n", false},
	} {
		res, err := a.TestMapping(spec, "x.csv", []byte(c.csv))
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if res.OK != c.ok {
			t.Errorf("%s: ok = %v, problems %v", c.name, res.OK, res.Problems)
		}
	}
}
