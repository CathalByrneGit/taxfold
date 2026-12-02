package checks

import (
	"strings"
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/money"
)

// withBalance makes a record in a file, row n, with the balance after it.
func withBalance(file string, row int, date string, amount, balance int64) model.Record {
	r := rec("Example Bank", "", date, amount, model.KindSpending)
	r.FileHash, r.Row = file+"0000000000000", row
	b := money.New(balance, "EUR")
	r.Balance = &b
	return r
}

func TestBalances(t *testing.T) {
	// Consistent, oldest first: no findings.
	ok := []model.Record{
		withBalance("a", 1, "2026-01-02", 10000, 10000),
		withBalance("a", 2, "2026-01-05", -2500, 7500),
		withBalance("a", 3, "2026-01-09", -500, 7000),
	}
	if fs := checkBalances(2026, ok); len(fs) != 0 {
		t.Fatalf("consistent: %+v", fs)
	}
	// The same statement listed newest first is read in balance order.
	rev := []model.Record{ok[2], ok[1], ok[0]}
	rev[0].Row, rev[1].Row, rev[2].Row = 1, 2, 3
	if fs := checkBalances(2026, rev); len(fs) != 0 {
		t.Fatalf("newest first: %+v", fs)
	}
	// A missing €40 between the second and third rows.
	gap := []model.Record{
		withBalance("b", 1, "2026-02-01", 10000, 10000),
		withBalance("b", 2, "2026-02-03", -2000, 8000),
		withBalance("b", 3, "2026-02-09", -1000, 3000), // 8000 - 1000 = 7000, not 3000
		withBalance("b", 4, "2026-02-10", -500, 2500),
	}
	fs := checkBalances(2026, gap)
	if len(fs) != 1 || fs[0].Check != "balance" || !strings.Contains(fs[0].Message, "EUR -40.00 is missing between them") {
		t.Fatalf("missing transaction: %+v", fs)
	}
	// Two statements with a month missing between them.
	jan := []model.Record{withBalance("c", 1, "2026-01-10", 1000, 5000), withBalance("c", 2, "2026-01-30", -1000, 4000)}
	mar := []model.Record{withBalance("d", 1, "2026-03-02", 500, 2500)} // 4000 + 500 would be 4500
	fs = checkBalances(2026, append(jan, mar...))
	if len(fs) != 1 || !strings.Contains(fs[0].Message, "Between 2026-01-30 and 2026-03-02 the balance moved by EUR -20.00") {
		t.Fatalf("missing statement: %+v", fs)
	}
	// Another year's breaks are not reported.
	if fs := checkBalances(2025, gap); len(fs) != 0 {
		t.Fatalf("other year: %+v", fs)
	}
	// Records without balances are ignored.
	plain := rec("Example Bank", "", "2026-01-01", 100, model.KindSpending)
	if fs := checkBalances(2026, []model.Record{plain}); len(fs) != 0 {
		t.Fatalf("no balances: %+v", fs)
	}
}
