package ie

import (
	"reflect"
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/model"
)

func disposal(t *testing.T, res *Result, id string) Disposal {
	t.Helper()
	for _, d := range res.Disposals {
		if d.TradeID == id {
			return d
		}
	}
	t.Fatalf("no disposal %s in %+v", id, res.Disposals)
	return Disposal{}
}

const q = model.QtyScale

// Revenue's examples (selling-or-disposing-of-shares page and TDM 19-04-03)
// give dates and quantities; the prices here are made up to show the effect.
func TestFourWeekIdentification(t *testing.T) {
	for _, c := range []struct {
		name   string
		trades []model.Trade
		lots   []string
		gain   int64
	}{
		{"Revenue example (Tara): the 2,000 sold are the 2,000 bought on 1 April", []model.Trade{
			trade("jan", "2026-01-02", "ALPHA", model.Buy, 1000*q, 100000), // €1.00 each
			trade("apr", "2026-04-01", "ALPHA", model.Buy, 2000*q, 400000), // €2.00 each
			trade("s", "2026-04-14", "ALPHA", model.Sell, 2000*q, 600000),  // €3.00 each
		}, []string{"apr"}, 200000}, // FIFO would have given a €3,000 gain
		{"excess over the window is matched first in, first out", []model.Trade{
			trade("jan", "2026-01-02", "ALPHA", model.Buy, 1000*q, 100000),
			trade("apr", "2026-04-01", "ALPHA", model.Buy, 2000*q, 400000),
			trade("s", "2026-04-14", "ALPHA", model.Sell, 2500*q, 750000),
		}, []string{"apr", "jan"}, 750000 - 400000 - 50000},
		{"within the window, latest first", []model.Trade{
			trade("a", "2026-04-01", "ALPHA", model.Buy, 100*q, 10000),
			trade("b", "2026-04-10", "ALPHA", model.Buy, 100*q, 20000),
			trade("s", "2026-04-14", "ALPHA", model.Sell, 150*q, 45000),
		}, []string{"b", "a"}, 45000 - 20000 - 5000},
		{"bought 27 days before: in the window", []model.Trade{
			trade("old", "2026-01-02", "ALPHA", model.Buy, 100*q, 10000),
			trade("new", "2026-03-18", "ALPHA", model.Buy, 100*q, 30000),
			trade("s", "2026-04-14", "ALPHA", model.Sell, 100*q, 40000),
		}, []string{"new"}, 10000},
		{"bought 28 days before: in the window", []model.Trade{
			trade("old", "2026-01-02", "ALPHA", model.Buy, 100*q, 10000),
			trade("new", "2026-03-17", "ALPHA", model.Buy, 100*q, 30000),
			trade("s", "2026-04-14", "ALPHA", model.Sell, 100*q, 40000),
		}, []string{"new"}, 10000},
		{"bought 29 days before: normal FIFO", []model.Trade{
			trade("old", "2026-01-02", "ALPHA", model.Buy, 100*q, 10000),
			trade("new", "2026-03-16", "ALPHA", model.Buy, 100*q, 30000),
			trade("s", "2026-04-14", "ALPHA", model.Sell, 100*q, 40000),
		}, []string{"old"}, 30000},
	} {
		t.Run(c.name, func(t *testing.T) {
			res, err := Compute(2026, nil, c.trades, model.DefaultSettings())
			if err != nil {
				t.Fatal(err)
			}
			d := disposal(t, res, "s")
			if !reflect.DeepEqual(d.Lots, c.lots) || d.Gain.Minor != c.gain {
				t.Errorf("lots %v gain %d, want %v %d", d.Lots, d.Gain.Minor, c.lots, c.gain)
			}
		})
	}
}

func TestFourWeekLossRestriction(t *testing.T) {
	sale := []model.Trade{
		trade("b", "2026-01-05", "ABCEE", model.Buy, 3000*q, 400000),
		trade("s", "2026-03-14", "ABCEE", model.Sell, 3000*q, 300000), // €1,000 loss
	}
	for _, c := range []struct {
		name       string
		back       []model.Trade
		restricted int64
		allowable  int64
	}{
		{"Revenue example (Jane): all 3,000 bought back on 1 April", []model.Trade{
			trade("r", "2026-04-01", "ABCEE", model.Buy, 3000*q, 310000)}, 100000, 0},
		{"a third bought back: a third restricted", []model.Trade{
			trade("r", "2026-04-01", "ABCEE", model.Buy, 1000*q, 100000)}, 33333, 66667},
		{"more bought back than sold: all restricted", []model.Trade{
			trade("r", "2026-04-01", "ABCEE", model.Buy, 5000*q, 500000)}, 100000, 0},
		{"bought back on day 28: restricted", []model.Trade{
			trade("r", "2026-04-11", "ABCEE", model.Buy, 3000*q, 300000)}, 100000, 0},
		{"bought back on day 29: allowable", []model.Trade{
			trade("r", "2026-04-12", "ABCEE", model.Buy, 3000*q, 300000)}, 0, 100000},
		{"a different share bought back: allowable", []model.Trade{
			trade("r", "2026-04-01", "OTHER", model.Buy, 3000*q, 300000)}, 0, 100000},
	} {
		t.Run(c.name, func(t *testing.T) {
			res, err := Compute(2026, nil, append(append([]model.Trade{}, sale...), c.back...), model.DefaultSettings())
			if err != nil {
				t.Fatal(err)
			}
			if got := disposal(t, res, "s").RestrictedLoss.Minor; got != c.restricted {
				t.Errorf("restricted = %d, want %d", got, c.restricted)
			}
			if got := fig(t, res, "cgt.losses"); got != c.allowable {
				t.Errorf("allowable losses = %d, want %d", got, c.allowable)
			}
			_, hasFig := res.Figure("cgt.losses.restricted")
			if hasFig != (c.restricted > 0) || hasFlag(res, "cgt.4week.s") != (c.restricted > 0) {
				t.Errorf("restricted figure %v / flag %v", hasFig, hasFlag(res, "cgt.4week.s"))
			}
		})
	}
	// A restricted loss is not carried forward either.
	res, err := Compute(2027, nil, append(append([]model.Trade{}, sale...), trade("r", "2026-04-01", "ABCEE", model.Buy, 3000*q, 310000),
		trade("x", "2027-02-01", "XYZ", model.Buy, 1*q, 1000), trade("y", "2027-03-01", "XYZ", model.Sell, 1*q, 2000)), model.DefaultSettings())
	if err != nil {
		t.Fatal(err)
	}
	if got := fig(t, res, "cgt.losses.carried"); got != 0 {
		t.Errorf("carried = %d, want 0 (restricted losses are not carried)", got)
	}
}

func TestFourWeekCryptoIsFlaggedNotApplied(t *testing.T) {
	trades := []model.Trade{
		trade("old", "2026-01-02", "BTC", model.Buy, 1*q, 100000),
		trade("new", "2026-04-01", "BTC", model.Buy, 1*q, 300000),
		trade("s", "2026-04-14", "BTC", model.Sell, 1*q, 400000),
	}
	for i := range trades {
		trades[i].Class = model.ClassCrypto
	}
	res, err := Compute(2026, nil, trades, model.DefaultSettings())
	if err != nil {
		t.Fatal(err)
	}
	if d := disposal(t, res, "s"); !reflect.DeepEqual(d.Lots, []string{"old"}) || !hasFlag(res, "cgt.4week-crypto.s") {
		t.Fatalf("crypto: lots %v, flags %+v", d.Lots, res.Flags)
	}
}
