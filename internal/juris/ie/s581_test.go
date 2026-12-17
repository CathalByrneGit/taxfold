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

// s581(3): a loss restricted because the shares were bought back within 4
// weeks is allowable against a gain on those shares when they are sold, up
// to that gain; any excess is lost.
func TestRestrictedLossReleased(t *testing.T) {
	for _, c := range []struct {
		name               string
		laterSale          int64 // proceeds of the bought-back shares
		released, gain     int64
		lossesYear, netYer int64
	}{
		// Loss 400 restricted; later gain 580 takes all of it.
		{"gain larger than the loss", 120000, 40000, 58000, 40000, 18000},
		// Later gain 100: 100 released, 300 lost.
		{"gain smaller than the loss", 72000, 10000, 10000, 10000, 0},
		// Later sale at a loss: nothing released.
		{"later sale at a loss", 50000, 0, -12000, 12000, -12000},
	} {
		t.Run(c.name, func(t *testing.T) {
			trades := []model.Trade{
				trade("b1", "2026-01-10", "X", model.Buy, 10*q, 100000),
				trade("s1", "2026-03-01", "X", model.Sell, 10*q, 60000), // loss 400
				trade("b2", "2026-03-15", "X", model.Buy, 10*q, 62000),  // bought back within 4 weeks
				trade("s2", "2026-09-01", "X", model.Sell, 10*q, c.laterSale),
			}
			res, err := Compute(2026, nil, trades, model.DefaultSettings())
			if err != nil {
				t.Fatal(err)
			}
			if d := disposal(t, res, "s1"); d.RestrictedLoss.Minor != 40000 {
				t.Fatalf("restricted = %+v", d)
			}
			d := disposal(t, res, "s2")
			if d.RestrictedUsed.Minor != c.released || d.Gain.Minor != c.gain {
				t.Fatalf("s2 = %+v", d)
			}
			if got := fig(t, res, "cgt.losses"); got != c.lossesYear {
				t.Errorf("losses = %d, want %d", got, c.lossesYear)
			}
			if got := fig(t, res, "cgt.net"); got != c.netYer {
				t.Errorf("net = %d, want %d", got, c.netYer)
			}
			if !hasFlag(res, "cgt.4week-release.s2") {
				t.Errorf("flags = %+v", res.Flags)
			}
			if c.released > 0 && fig(t, res, "cgt.losses.released") != c.released {
				t.Errorf("released figure = %d", fig(t, res, "cgt.losses.released"))
			}
		})
	}
	// Released in a later year: the 2027 report counts it there.
	trades := []model.Trade{
		trade("b1", "2026-01-10", "X", model.Buy, 10*q, 100000),
		trade("s1", "2026-03-01", "X", model.Sell, 10*q, 60000),
		trade("b2", "2026-03-15", "X", model.Buy, 4*q, 24800),  // only 4 bought back: 4/10 of the loss restricted
		trade("s2", "2027-02-01", "X", model.Sell, 4*q, 40000), // gain 152
	}
	res, err := Compute(2027, nil, trades, model.DefaultSettings())
	if err != nil {
		t.Fatal(err)
	}
	// 2026: loss 400, 160 restricted, 240 allowable and carried into 2027.
	if d := disposal(t, res, "s2"); d.RestrictedUsed.Minor != 15200 {
		t.Fatalf("2027 sale = %+v", d)
	}
	if fig(t, res, "cgt.losses.carried") != 24000 || fig(t, res, "cgt.losses") != 15200 {
		t.Fatalf("2027 figures %+v", res.Figures)
	}
}

// Holdings in a past year's report are those at that year's end.
func TestHoldingsAtYearEnd(t *testing.T) {
	trades := []model.Trade{
		trade("b1", "2026-01-10", "X", model.Buy, 2*q, 2000),
		trade("b2", "2027-01-10", "X", model.Buy, 3*q, 3000),
		trade("b3", "2027-02-10", "Y", model.Buy, 1*q, 1000),
	}
	res, err := Compute(2026, nil, trades, model.DefaultSettings())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Holdings) != 1 || res.Holdings[0].Asset != "X" || res.Holdings[0].Qty != 2*q {
		t.Fatalf("2026 holdings = %+v", res.Holdings)
	}
	if res, _ = Compute(2027, nil, trades, model.DefaultSettings()); len(res.Holdings) != 2 || res.Holdings[0].Qty != 5*q {
		t.Fatalf("2027 holdings = %+v", res.Holdings)
	}
}

// Staking rewards are received, not bought, so they must not raise the
// "bought within 4 weeks" flag; a real purchase beside them still does.
func TestFourWeekCryptoFlagIgnoresRewards(t *testing.T) {
	for _, c := range []struct {
		name string
		side model.Side
		want bool
	}{
		{"reward in the window", model.Reward, false},
		{"purchase in the window", model.Buy, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			trades := []model.Trade{
				trade("old", "2026-01-02", "ADA", model.Buy, 10*q, 100000),
				trade("recent", "2026-11-25", "ADA", c.side, 1*q, 0),
				trade("s", "2026-11-30", "ADA", model.Sell, 5*q, 400000),
			}
			for i := range trades {
				trades[i].Class = model.ClassCrypto
			}
			res, err := Compute(2026, nil, trades, model.DefaultSettings())
			if err != nil {
				t.Fatal(err)
			}
			if got := hasFlag(res, "cgt.4week-crypto.s"); got != c.want {
				t.Fatalf("flagged = %v, want %v: %+v", got, c.want, res.Flags)
			}
		})
	}
}
