package app

import (
	"os"
	"testing"
)

func TestAssetNames(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if n := a.AssetNames(); n == nil || len(n) != 0 {
		t.Fatalf("empty profile: %v", n)
	}
	raw, err := os.ReadFile("../../testdata/degiro_transactions_2026.csv")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Import("Transactions.csv", raw, ""); err != nil {
		t.Fatal(err)
	}
	if got := a.AssetNames()["US00SYNTH001"]; got != "EXAMPLE CORP" {
		t.Fatalf("name = %q", got)
	}
}
