package ie

import (
	"strings"
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/money"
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

// A position closed by the broker for cash disposes of the whole holding.
func TestPositionClosure(t *testing.T) {
	trades := []model.Trade{
		trade("b1", "2022-01-10", "GONE", model.Buy, 2*q, 10000),
		trade("b2", "2022-02-10", "GONE", model.Buy, 1*q, 5000),
		trade("x", "2023-04-14", "GONE", model.Split, -2*q, 0), // consolidation: 1 share left
		trade("c", "2026-03-29", "GONE", model.Close, 0, 6),
		trade("e", "2026-04-01", "NONE", model.Close, 0, 100),
	}
	res, err := Compute(2026, nil, trades, model.DefaultSettings())
	if err != nil {
		t.Fatal(err)
	}
	d := disposal(t, res, "c")
	if d.Qty != q || d.Cost.Minor != 15000 || d.Gain.Minor != 6-15000 || hasFlag(res, "cgt.close-empty.c") {
		t.Fatalf("closure = %+v, flags %+v", d, res.Flags)
	}
	if !hasFlag(res, "cgt.close-empty.e") {
		t.Fatalf("closing a holding taxfold lacks must be flagged: %+v", res.Flags)
	}
	if fig(t, res, "cgt.losses") != 15000-6 {
		t.Fatalf("losses = %d", fig(t, res, "cgt.losses"))
	}
}

// Crypto rewards join the pool at the value given (zero if none) and the
// year's rewards are flagged once; coins sent out are flagged, not applied.
func TestCryptoRewardsAndMoves(t *testing.T) {
	crypto := func(tr model.Trade) model.Trade { tr.Class = model.ClassCrypto; return tr }
	trades := []model.Trade{
		crypto(trade("b", "2025-01-05", "EXC", model.Buy, 1*q, 1000)),
		crypto(trade("r0", "2025-06-01", "EXC", model.Reward, 1*q, 0)), // earlier year: not in this year's flag
		crypto(trade("r1", "2026-02-01", "EXC", model.Reward, 1*q, 0)),
		crypto(trade("r2", "2026-02-02", "EXD", model.Reward, q/2, 300)),
		crypto(trade("m", "2026-03-01", "EXC", model.Action, -q, 0)),
		crypto(trade("s", "2026-11-01", "EXC", model.Sell, 2*q, 9000)),
	}
	res, err := Compute(2026, nil, trades, model.DefaultSettings())
	if err != nil {
		t.Fatal(err)
	}
	// The coin sent out took the bought lot (first in, first out); the sale
	// matches the two rewards, at zero cost.
	if d := disposal(t, res, "s"); d.Cost.Minor != 0 || len(d.Lots) != 2 || d.Lots[0] != "r0" || hasFlag(res, "cgt.unmatched") {
		t.Fatalf("sale = %+v, flags %+v", d, res.Flags)
	}
	var reward *Flag
	for i, f := range res.Flags {
		if f.ID == "crypto.rewards.2026" {
			reward = &res.Flags[i]
		}
	}
	if reward == nil || len(reward.Refs) != 2 || !strings.Contains(reward.Message, "1 EXC, 0.5 EXD") || !strings.Contains(reward.Message, "1 of them with no value") {
		t.Fatalf("reward flag = %+v", reward)
	}
	if !hasFlag(res, "cgt.action.m") {
		t.Fatalf("flags = %+v", res.Flags)
	}
	for _, f := range res.Flags {
		if f.ID == "cgt.action.m" && !strings.Contains(f.Message, "sent out of") {
			t.Fatalf("crypto move message = %s", f.Message)
		}
	}
}

// A rename (ticker change or token migration) moves the holding with its
// cost and dates; a quantity, if given, rescales it.
func TestRename(t *testing.T) {
	for _, c := range []struct {
		name   string
		newQty int64
		sell   int64
		cost   int64
	}{
		{"1:1 keeps quantity", 0, 3 * q, 3000},
		{"1:10 swap", 30 * q, 15 * q, 1500},
	} {
		t.Run(c.name, func(t *testing.T) {
			trades := []model.Trade{
				trade("b1", "2024-01-01", "OLDT", model.Buy, 1*q, 1000),
				trade("b2", "2024-02-01", "OLDT", model.Buy, 2*q, 2000),
				trade("n", "2024-12-01", "NEWT", model.Buy, 1*q, 5000), // bought after b1, b2: matched after them
				{ID: "r", Date: "2025-09-01", Asset: "NEWT", Side: model.Rename, Qty: c.newQty, From: "OLDT", Total: money.New(0, "EUR")},
				trade("s", "2026-05-01", "NEWT", model.Sell, c.sell, 9000),
				trade("o", "2026-06-01", "OLDT", model.Sell, 1*q, 100), // nothing left under the old name
			}
			res, err := Compute(2026, nil, trades, model.DefaultSettings())
			if err != nil {
				t.Fatal(err)
			}
			if d := disposal(t, res, "s"); d.Cost.Minor != c.cost || d.Lots[0] != "b1" {
				t.Fatalf("sale = %+v flags %+v", d, res.Flags)
			}
			if !hasFlag(res, "cgt.unmatched.o") || hasFlag(res, "cgt.rename.r") {
				t.Fatalf("flags = %+v", res.Flags)
			}
		})
	}
	res, err := Compute(2026, nil, []model.Trade{{ID: "r", Date: "2026-01-01", Asset: "B", From: "A", Side: model.Rename, Total: money.New(0, "EUR")}}, model.DefaultSettings())
	if err != nil || !hasFlag(res, "cgt.rename.r") {
		t.Fatalf("rename of nothing: %v %+v", err, res)
	}
}
