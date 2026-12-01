package ie

import (
	"strings"
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/money"
)

func fund(id, date, isin string, side model.Side, qty, total int64) model.Trade {
	return model.Trade{ID: id, Date: date, Asset: "ETF-" + isin[len(isin)-3:], ISIN: isin, Side: side, Qty: qty,
		Total: money.New(total, "EUR"), Class: model.ClassFund}
}

const ieISIN = "IE00SYNTH001" // synthetic, Irish-domiciled
const luISIN = "LU00SYNTH002" // synthetic, Luxembourg-domiciled

func TestExitTaxRateByYear(t *testing.T) {
	cases := []struct {
		year int
		want int64 // tax on a €100 gain, cents
	}{
		{2026, 3800}, // 38% in 2026
		{2027, 3500}, // 35% from 1 January 2027
	}
	for _, c := range cases {
		y := c.year
		trades := []model.Trade{
			fund("b", "2025-02-01", ieISIN, model.Buy, 2*model.QtyScale, 20000),
			fund("s", itoa(y)+"-06-01", ieISIN, model.Sell, 1*model.QtyScale, 20000), // cost 100, gain 100
		}
		res, err := Compute(y, nil, trades, model.DefaultSettings())
		if err != nil {
			t.Fatal(err)
		}
		if got := fig(t, res, "funds.gains"); got != 10000 {
			t.Fatalf("%d gains = %d", y, got)
		}
		if got := fig(t, res, "funds.gains.tax"); got != c.want {
			t.Errorf("%d exit tax = %d, want %d", y, got, c.want)
		}
		if len(res.Disposals) != 0 {
			t.Errorf("%d: fund sale must not appear as a CGT disposal", y)
		}
	}
}

func TestExitTaxOverrideAndLosses(t *testing.T) {
	set := model.DefaultSettings()
	set.ExitTaxRateBps = 4100
	trades := []model.Trade{
		fund("b1", "2026-01-10", ieISIN, model.Buy, 1*model.QtyScale, 10000),
		fund("s1", "2026-03-10", ieISIN, model.Sell, 1*model.QtyScale, 15000), // +50
		fund("b2", "2026-01-10", luISIN, model.Buy, 1*model.QtyScale, 10000),
		fund("s2", "2026-04-10", luISIN, model.Sell, 1*model.QtyScale, 7000), // -30, no relief
	}
	recs := []model.Record{{ID: "d1", Date: "2026-06-30", Amount: money.New(2000, "EUR"), Withheld: money.New(0, "EUR"), Kind: model.KindFundDistribution}}
	res, err := Compute(2026, recs, trades, set)
	if err != nil {
		t.Fatal(err)
	}
	if got := fig(t, res, "funds.gains.tax"); got != 2050 { // 41% of 50, losses not offset
		t.Errorf("override tax = %d, want 2050", got)
	}
	if got := fig(t, res, "funds.losses"); got != 3000 {
		t.Errorf("losses = %d", got)
	}
	if got := fig(t, res, "funds.distributions.tax"); got != 820 { // 41% of 20
		t.Errorf("distribution tax = %d, want 820", got)
	}
	if !hasFlag(res, "fund.eu-domicile") || !hasTask(res, "file.form11") {
		t.Error("buying a Luxembourg fund should require Form 11")
	}
	if hasTask(res, "file.form12") {
		t.Error("Form 11 replaces Form 12; both must not be listed")
	}
	found := false
	for _, v := range res.Rules {
		if v.ID == "settings.exit.rate" {
			found = true
		}
	}
	if !found {
		t.Error("an overridden rate must be listed among the rules used")
	}
}

func TestDeemedDisposal(t *testing.T) {
	trades := []model.Trade{
		fund("old", "2018-05-15", ieISIN, model.Buy, 3*model.QtyScale, 30000),
		fund("part", "2020-01-01", ieISIN, model.Sell, 1*model.QtyScale, 12000), // FIFO from "old"
		fund("next", "2019-03-01", luISIN, model.Buy, 1*model.QtyScale, 5000),
	}
	res, err := Compute(2026, nil, trades, model.DefaultSettings())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.DeemedDisposals) != 1 {
		t.Fatalf("deemed disposals = %d, want 1", len(res.DeemedDisposals))
	}
	d := res.DeemedDisposals[0]
	if d.Date != "2026-05-15" || d.Qty != 2*model.QtyScale || d.Cost.Minor != 20000 {
		t.Errorf("deemed disposal = %+v", d)
	}
	if !hasTask(res, "fund.deemed.old") || !hasTask(res, "file.funds") {
		t.Error("expected valuation and declaration tasks")
	}
	if !hasFlag(res, "fund.deemed.upcoming.next") {
		t.Error("expected a heads-up for the 2027 anniversary")
	}
}

func TestUnknownDomicileFlagged(t *testing.T) {
	tr := model.Trade{ID: "x", Date: "2026-02-02", Asset: "SOMEETF", Side: model.Buy, Qty: model.QtyScale,
		Total: money.New(10000, "EUR"), Class: model.ClassFund}
	res, err := Compute(2026, nil, []model.Trade{tr}, model.DefaultSettings())
	if err != nil {
		t.Fatal(err)
	}
	if !hasFlag(res, "fund.unknown-domicile") {
		t.Error("a fund bought without an ISIN must be flagged")
	}
}

func itoa(n int) string {
	return string(rune('0'+n/1000)) + string(rune('0'+n/100%10)) + string(rune('0'+n/10%10)) + string(rune('0'+n%10))
}

func TestUpcomingDeemedDisposals(t *testing.T) {
	trades := []model.Trade{
		fund("a", "2018-03-12", ieISIN, model.Buy, 2*model.QtyScale, 14000), // 8 years: 2026, 16 years: 2034
		fund("b", "2024-02-05", ieISIN, model.Buy, 1*model.QtyScale, 11000), // 2032
		fund("c", "2020-05-01", luISIN, model.Buy, 1*model.QtyScale, 5000),  // sold in full below
		fund("d", "2027-01-10", luISIN, model.Sell, 1*model.QtyScale, 6000),
	}
	cases := []struct {
		after int
		want  []string // trade:date
	}{
		{2025, []string{"a:2026-03-12", "b:2032-02-05"}},
		{2026, []string{"b:2032-02-05", "a:2034-03-12"}}, // the 2026 anniversary has passed; next is 16 years
		{2033, []string{"a:2034-03-12", "b:2040-02-05"}},
	}
	for _, c := range cases {
		var got []string
		for _, d := range UpcomingDeemedDisposals(trades, c.after) {
			got = append(got, d.TradeID+":"+d.Date)
		}
		if strings.Join(got, ",") != strings.Join(c.want, ",") {
			t.Errorf("after %d: got %v, want %v", c.after, got, c.want)
		}
	}
	// Partly sold lots keep their remaining quantity and cost.
	part := append(trades[:2:2], fund("s", "2026-01-05", ieISIN, model.Sell, 1*model.QtyScale, 9000))
	ds := UpcomingDeemedDisposals(part, 2025)
	if len(ds) != 2 || ds[0].TradeID != "a" || ds[0].Qty != model.QtyScale || ds[0].Cost.Minor != 7000 {
		t.Fatalf("after partial sale: %+v", ds)
	}
	if out := UpcomingDeemedDisposals(nil, 2026); out == nil || len(out) != 0 {
		t.Fatal("no trades must give [], not nil")
	}
}
