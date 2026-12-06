package ie

import (
	"strings"
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/money"
)

func rec(id, inst, date string, minor int64, kind model.Kind) model.Record {
	return model.Record{ID: id, Institution: inst, Date: date, Amount: money.New(minor, "EUR"),
		Withheld: money.New(0, "EUR"), Kind: kind}
}

func trade(id, date, asset string, side model.Side, qty, total int64) model.Trade {
	return model.Trade{ID: id, Date: date, Asset: asset, Side: side, Qty: qty, Total: money.New(total, "EUR")}
}

func fig(t *testing.T, r *Result, id string) int64 {
	t.Helper()
	f, ok := r.Figure(id)
	if !ok {
		t.Fatalf("missing figure %s", id)
	}
	return f.Amount.Minor
}

func hasFlag(r *Result, prefix string) bool {
	for _, f := range r.Flags {
		if strings.HasPrefix(f.ID, prefix) {
			return true
		}
	}
	return false
}

func TestRevenueDividendExample(t *testing.T) {
	// Revenue: net dividend €750 after 25% DWT = gross €1,000, DWT €250.
	if g := grossUp(75000, 2500); g != 100000 {
		t.Fatalf("grossUp = %d, want 100000", g)
	}
}

func TestInterestAndDividends(t *testing.T) {
	recs := []model.Record{
		rec("r1", "Revolut", "2026-04-01", 184, model.KindInterest),
		rec("b1", "bunq", "2026-06-30", 321, model.KindInterest),
		rec("z1", "Raisin", "2026-12-31", 1792, model.KindInterest),
		rec("a1", "AIB", "2026-06-30", 40, model.KindInterest),
		rec("a2", "AIB", "2026-03-05", 7500, model.KindDividendIrish),
		rec("old", "bunq", "2025-06-30", 999, model.KindInterest), // other year: ignored
	}
	set := model.DefaultSettings()
	set.MarginalRateBps = 4000
	res, err := Compute(2026, recs, nil, set)
	if err != nil {
		t.Fatal(err)
	}
	if got := fig(t, res, "interest.dirt_paid"); got != 40 {
		t.Errorf("dirt_paid = %d", got)
	}
	if got := fig(t, res, "interest.untaxed"); got != 2297 {
		t.Errorf("untaxed = %d, want 2297", got)
	}
	if got := fig(t, res, "interest.untaxed.tax"); got != 758 { // 22.97 * 33% = 7.5801
		t.Errorf("untaxed tax = %d, want 758", got)
	}
	if got := fig(t, res, "dividends.irish.gross"); got != 10000 {
		t.Errorf("dividend gross = %d", got)
	}
	if got := fig(t, res, "dividends.irish.dwt"); got != 2500 {
		t.Errorf("dwt = %d", got)
	}
	if got := fig(t, res, "dividends.tax"); got != 1500 { // 40% of 100 = 40, less 25 DWT
		t.Errorf("dividend tax = %d, want 1500", got)
	}
	if !hasFlag(res, "dirt-unknown.revolut") || !hasFlag(res, "dirt-unknown.bunq") {
		t.Error("expected DIRT-unknown flags for Revolut and bunq")
	}
	if !hasTask(res, "file.form12") || hasTask(res, "file.form11") {
		t.Error("small non-PAYE income should mean Form 12")
	}
}

func TestDIRTSettingRespected(t *testing.T) {
	set := model.DefaultSettings()
	set.DIRTAtSource["Revolut"] = model.Yes
	res, err := Compute(2026, []model.Record{rec("r1", "Revolut", "2026-04-01", 184, model.KindInterest)}, nil, set)
	if err != nil {
		t.Fatal(err)
	}
	if fig(t, res, "interest.dirt_paid") != 184 || hasFlag(res, "dirt-unknown") {
		t.Fatal("setting DIRT at source = yes should remove the interest from the untaxed total")
	}
}

func TestForm11Threshold(t *testing.T) {
	set := model.DefaultSettings()
	res, err := Compute(2026, []model.Record{rec("d", "Broker", "2026-05-01", 600000, model.KindDividendForeign)}, nil, set)
	if err != nil {
		t.Fatal(err)
	}
	if !hasTask(res, "file.form11") {
		t.Fatal("€6,000 of non-PAYE income should require Form 11")
	}
	if !hasFlag(res, "settings.marginal-rate") {
		t.Fatal("missing marginal rate must be flagged, not guessed")
	}
}

func TestCGTFIFOAndExemption(t *testing.T) {
	trades := []model.Trade{
		trade("t1", "2024-03-01", "BTC", model.Buy, 1_000_000, 55000),
		trade("t2", "2025-06-10", "BTC", model.Buy, 500_000, 42000),
		trade("t3", "2026-11-20", "BTC", model.Sell, 800_000, 64000),
		trade("t4", "2026-12-01", "ETH", model.Buy, 20_000_000, 60000),
		trade("t5", "2026-12-20", "ETH", model.Sell, 10_000_000, 25000),
	}
	res, err := Compute(2026, nil, trades, model.DefaultSettings())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Disposals) != 2 {
		t.Fatalf("disposals = %d", len(res.Disposals))
	}
	if d := res.Disposals[0]; d.Cost.Minor != 44000 || d.Gain.Minor != 20000 || d.Period != "initial" {
		t.Errorf("BTC disposal = %+v", d)
	}
	if d := res.Disposals[1]; d.Gain.Minor != -5000 || d.Period != "later" {
		t.Errorf("ETH disposal = %+v", d)
	}
	if fig(t, res, "cgt.net") != 15000 || fig(t, res, "cgt.tax") != 0 {
		t.Error("€150 net gain is inside the €1,270 exemption: tax must be 0")
	}
	if !hasTask(res, "file.cg1") {
		t.Error("a CGT return is required even when no tax is due")
	}
	if hasTask(res, "pay.cgt.initial") {
		t.Error("no payment task expected")
	}
}

func TestCGTRevenueExampleAndPeriods(t *testing.T) {
	// Revenue example: gain €4,050, less €1,270 exemption = €2,780 at 33% = €917.40.
	trades := []model.Trade{
		trade("b", "2026-01-10", "XYZ", model.Buy, 100*model.QtyScale, 600000),
		trade("s", "2026-12-10", "XYZ", model.Sell, 100*model.QtyScale, 1005000),
	}
	res, err := Compute(2026, nil, trades, model.DefaultSettings())
	if err != nil {
		t.Fatal(err)
	}
	if got := fig(t, res, "cgt.tax"); got != 91740 {
		t.Fatalf("cgt.tax = %d, want 91740", got)
	}
	if !hasTask(res, "pay.cgt.later") || hasTask(res, "pay.cgt.initial") {
		t.Fatal("a December gain is paid in the later period (31 January)")
	}
}

func TestCGTLossCarryForwardAndFourWeekFlag(t *testing.T) {
	trades := []model.Trade{
		trade("b1", "2025-01-10", "ABC", model.Buy, 10*model.QtyScale, 300000),
		trade("s1", "2025-05-10", "ABC", model.Sell, 10*model.QtyScale, 100000), // 2025 loss €2,000
		trade("b2", "2025-05-20", "ABC", model.Buy, 1*model.QtyScale, 10000),    // within 4 weeks
		trade("b3", "2026-01-10", "DEF", model.Buy, 1*model.QtyScale, 100000),
		trade("s3", "2026-03-10", "DEF", model.Sell, 1*model.QtyScale, 500000), // 2026 gain €4,000
	}
	res, err := Compute(2026, nil, trades, model.DefaultSettings())
	if err != nil {
		t.Fatal(err)
	}
	// 1 of the 10 shares sold at a loss was bought back within 4 weeks, so
	// s581(3) restricts a tenth of the €2,000 loss: €1,800 carries forward.
	if got := fig(t, res, "cgt.losses.carried"); got != 180000 {
		t.Fatalf("carried = %d, want 180000", got)
	}
	// 4,000 - 1,800 - 1,270 = 930 at 33% = 306.90
	if got := fig(t, res, "cgt.tax"); got != 30690 {
		t.Fatalf("cgt.tax = %d, want 30690", got)
	}
	if !hasFlag(res, "cgt.4week.s1") {
		t.Fatal("expected a 4-week rule flag: ABC was rebought 10 days after the loss")
	}
}

func TestUnsupportedYear(t *testing.T) {
	if _, err := Compute(1999, nil, nil, model.DefaultSettings()); err == nil {
		t.Fatal("expected error for unsupported year")
	}
}

func TestEveryRuleHasSource(t *testing.T) {
	for _, y := range Years() {
		r, _ := For(y)
		for _, v := range append(append(r.All(), r.SchemeCost), r.Reliefs.all()...) {
			if v.ID == "" || !strings.HasPrefix(v.Source, "https://") {
				t.Errorf("%d: rule %q has no source", y, v.ID)
			}
		}
	}
}

func TestEmptyYearHasEmptyListsNotNil(t *testing.T) {
	res, err := Compute(2027, nil, nil, model.DefaultSettings())
	if err != nil {
		t.Fatal(err)
	}
	if res.Figures == nil || res.Flags == nil || res.Disposals == nil || res.FundDisposals == nil || res.DeemedDisposals == nil {
		t.Fatal("result lists must be empty, not nil")
	}
}
