package app

import (
	"strings"
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/ingest"
	"github.com/CathalByrneGit/taxfold/internal/store/storetest"
)

// A DEGIRO snapshot is compared with the holdings from the trades imported.
func TestImportPortfolioSnapshot(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	snap := storetest.Fixture(t, "degiro_portfolio_2026.csv")
	r := a.ImportOne("portfolio.csv", snap, "")
	if !r.OK || !strings.Contains(r.Message, "a snapshot of 2 positions") || !strings.Contains(strings.Join(r.Warnings, "\n"), "2 position(s) have no purchases in taxfold") {
		t.Fatalf("before trades: %+v", r)
	}
	if r := a.ImportOne("tx.csv", storetest.Fixture(t, "degiro_transactions_2026.csv"), ""); !r.OK {
		t.Fatalf("transactions: %+v", r)
	}
	// Trades give EXAMPLE CORP 6 - 2 = 4 and the fund 1 + 3 = 4: both match.
	w := strings.Join(a.ComparePositions(mustPositions(t, snap)), "\n")
	if !strings.Contains(w, "2 position(s) match") || strings.Contains(w, "no purchases") {
		t.Fatalf("after trades: %s", w)
	}
}

func mustPositions(t *testing.T, raw []byte) []ingest.Position {
	t.Helper()
	res, err := ingest.Parse(raw, "")
	if err != nil {
		t.Fatal(err)
	}
	return res.Positions
}
