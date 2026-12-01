package main

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite golden files")

func runCLI(t *testing.T, dir string, args ...string) string {
	t.Helper()
	var out bytes.Buffer
	if err := run(append(args, "--dir", dir), &out); err != nil {
		t.Fatalf("taxfold %v: %v", args, err)
	}
	return out.String()
}

// TestEndToEnd imports every fixture, makes one human correction, sets the
// marginal rate and compares the 2026 report with a reviewed golden file.
func TestEndToEnd(t *testing.T) {
	dir := t.TempDir()
	td := filepath.Join("..", "..", "testdata")
	files := []string{"revolut_2026.csv", "bunq_2026.csv", "raisin_2026.csv", "aib_2026.csv", "trades_2026.csv", "funds_2026.csv", "broker_cash_2026.csv"}
	var paths []string
	for _, f := range files {
		paths = append(paths, filepath.Join(td, f))
	}
	out := runCLI(t, dir, append([]string{"import"}, paths...)...)
	if !strings.Contains(out, "revolut profile, 6 records") {
		t.Fatalf("import output:\n%s", out)
	}
	if again := runCLI(t, dir, "import", paths[0]); !strings.Contains(again, "already imported") {
		t.Fatalf("re-import should be a no-op:\n%s", again)
	}

	// The AIB dividend is from an Irish company: queue and apply the correction.
	recs := runCLI(t, dir, "records", "--year", "2026")
	var divID string
	for _, line := range strings.Split(recs, "\n") {
		if strings.Contains(line, "DIVIDEND") {
			divID = strings.Fields(line)[0]
		}
	}
	if divID == "" {
		t.Fatalf("dividend record not found:\n%s", recs)
	}
	runCLI(t, dir, "set-kind", divID, "dividend_irish")
	runCLI(t, dir, "review", "apply")
	runCLI(t, dir, "settings", "--marginal", "40")

	report := runCLI(t, dir, "report", "--year", "2026")
	golden := filepath.Join(td, "report_2026.golden")
	if *update {
		if err := os.WriteFile(golden, []byte(report), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("%v (run `go test ./cmd/taxfold -update` and review the file)", err)
	}
	if report != string(want) {
		t.Fatalf("report differs from golden.\n--- got ---\n%s", report)
	}

	ex := runCLI(t, dir, "explain", "interest.untaxed", "--year", "2026")
	for _, want := range []string{"Revolut", "bunq", "Raisin", "revolut_2026.csv", "ie.dirt.rate"} {
		if !strings.Contains(ex, want) {
			t.Errorf("explain missing %q:\n%s", want, ex)
		}
	}
}
