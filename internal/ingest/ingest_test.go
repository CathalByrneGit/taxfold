package ingest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/model"
)

func load(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestFixturesDetectAndParse(t *testing.T) {
	cases := []struct {
		file, profile string
		records       int
		skipped       int
		amounts       []int64 // first N record amounts in cents
	}{
		{"revolut_2026.csv", "revolut", 6, 1, []int64{50000, -4215, -30000, 184, -10050, 2500}},
		{"bunq_2026.csv", "bunq", 3, 0, []int64{-1250, 321, 121000}},
		{"raisin_2026.csv", "raisin", 2, 0, []int64{70000, 1792}},
		{"aib_2026.csv", "aib", 4, 0, []int64{310000, 7500, 40, -8820}},
	}
	for _, c := range cases {
		t.Run(c.file, func(t *testing.T) {
			res, err := Parse(load(t, c.file), "")
			if err != nil {
				t.Fatal(err)
			}
			if res.Profile != c.profile {
				t.Fatalf("profile = %s, want %s", res.Profile, c.profile)
			}
			if len(res.Records) != c.records || res.Skipped != c.skipped {
				t.Fatalf("records=%d skipped=%d, want %d/%d", len(res.Records), res.Skipped, c.records, c.skipped)
			}
			for i, want := range c.amounts {
				if got := res.Records[i].Amount.Minor; got != want {
					t.Errorf("record %d amount = %d, want %d", i, got, want)
				}
				if res.Records[i].Amount.Currency != "EUR" {
					t.Errorf("record %d currency = %s", i, res.Records[i].Amount.Currency)
				}
			}
			if !res.Verified && len(res.Warnings) == 0 {
				t.Error("unverified profile must warn")
			}
		})
	}
}

func TestRaisinMarksInterest(t *testing.T) {
	res, err := Parse(load(t, "raisin_2026.csv"), "")
	if err != nil {
		t.Fatal(err)
	}
	if r := res.Records[1]; r.Kind != model.KindInterest || r.KindBy != "profile" {
		t.Fatalf("got %s by %s", r.Kind, r.KindBy)
	}
}

func TestTrades(t *testing.T) {
	res, err := Parse(load(t, "trades_2026.csv"), "")
	if err != nil {
		t.Fatal(err)
	}
	if res.Profile != "trades" || len(res.Trades) != 5 {
		t.Fatalf("profile=%s trades=%d", res.Profile, len(res.Trades))
	}
	if q := res.Trades[2].Qty; q != 800_000 {
		t.Fatalf("qty = %d, want 800000 (0.008 BTC)", q)
	}
}

func TestRedactsAccounts(t *testing.T) {
	res, err := Parse(load(t, "aib_2026.csv"), "")
	if err != nil {
		t.Fatal(err)
	}
	acc := res.Records[0].Account
	if !strings.HasSuffix(acc, "0001") || strings.ContainsAny(strings.TrimSuffix(acc, "0001"), "0123456789") {
		t.Fatalf("account not redacted: %q", acc)
	}
}

func TestUnknownHeaders(t *testing.T) {
	if _, err := Parse([]byte("foo,bar\n1,2\n"), ""); err == nil {
		t.Fatal("expected error for unrecognised columns")
	}
}

func TestParseAmount(t *testing.T) {
	cases := map[string]int64{
		"1,234.56": 123456, "1.234,56": 123456, "-3,50": -350, "€12.00": 1200,
		"(12.00)": -1200, "1,234": 123400, "88.20": 8820,
	}
	for in, want := range cases {
		a, err := parseAmount(in, "EUR")
		if err != nil || a.Minor != want {
			t.Errorf("parseAmount(%q) = %d, %v; want %d", in, a.Minor, err, want)
		}
	}
}
