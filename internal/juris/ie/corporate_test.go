package ie

import (
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/model"
)

// TCA 1997 s584: a reorganisation (split or consolidation) is not a
// disposal; the new holding keeps the original cost.
func TestSplitsKeepCost(t *testing.T) {
	for _, c := range []struct {
		name    string
		change  int64 // signed change in shares
		sellQty int64
		cost    int64 // matched cost of the sale
	}{
		{"2-for-1 split, sell all", 10 * q, 20 * q, 100000},
		{"2-for-1 split, sell half", 10 * q, 10 * q, 50000},
		{"10-to-1 consolidation, sell all", -9 * q, 1 * q, 100000},
	} {
		t.Run(c.name, func(t *testing.T) {
			trades := []model.Trade{
				trade("b1", "2025-02-01", "SPLT", model.Buy, 4*q, 40000),
				trade("b2", "2025-03-01", "SPLT", model.Buy, 6*q, 60000),
				trade("x", "2025-06-01", "SPLT", model.Split, c.change, 0),
				trade("s", "2026-05-01", "SPLT", model.Sell, c.sellQty, 200000),
			}
			res, err := Compute(2026, nil, trades, model.DefaultSettings())
			if err != nil {
				t.Fatal(err)
			}
			d := disposal(t, res, "s")
			if d.Cost.Minor != c.cost || hasFlag(res, "cgt.unmatched") || hasFlag(res, "cgt.split") {
				t.Fatalf("cost %d (want %d), flags %+v", d.Cost.Minor, c.cost, res.Flags)
			}
		})
	}
}

func TestCorporateActionsFlagged(t *testing.T) {
	trades := []model.Trade{
		trade("x", "2026-02-01", "NOPE", model.Split, 5*q, 0), // nothing held
		trade("b", "2025-02-01", "OLDCO", model.Buy, 2*q, 10000),
		trade("a", "2026-11-17", "OLDCO", model.Action, -2*q, 0),
		trade("s", "2026-12-01", "OLDCO", model.Sell, 2*q, 30000),
	}
	res, err := Compute(2026, nil, trades, model.DefaultSettings())
	if err != nil {
		t.Fatal(err)
	}
	if !hasFlag(res, "cgt.split.x") || !hasFlag(res, "cgt.action.a") {
		t.Fatalf("flags = %+v", res.Flags)
	}
	// The action is not applied: the OLDCO shares are still there to match.
	if d := disposal(t, res, "s"); d.Cost.Minor != 10000 {
		t.Fatalf("cost = %d", d.Cost.Minor)
	}
}

func TestRescaleExact(t *testing.T) {
	type l struct{ qty int64 }
	lots := []l{{3 * q}, {3 * q}, {3 * q}}
	out := rescale(lots, 9*q, 10*q, func(x *l) *int64 { return &x.qty })
	var total int64
	for _, x := range out {
		total += x.qty
	}
	if total != 10*q || lots[0].qty != 3*q {
		t.Fatalf("total %d (want %d); input changed: %v", total, 10*q, lots)
	}
	big := []l{{900_000_000 * q}}
	if got := rescale(big, 900_000_000*q, 1_800_000_000*q, func(x *l) *int64 { return &x.qty }); got[0].qty != 1_800_000_000*q {
		t.Fatalf("large quantities overflowed: %d", got[0].qty)
	}
}
