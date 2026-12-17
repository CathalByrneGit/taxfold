package ie

import (
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/money"
)

func foreignDiv(id, inst string, net, withheld int64) model.Record {
	return model.Record{ID: id, Institution: inst, Date: "2026-05-14", Amount: money.New(net, "EUR"),
		Withheld: money.New(withheld, "EUR"), Kind: model.KindDividendForeign}
}

// Revenue: foreign dividends are taxed on the gross amount at the marginal
// rate, with credit for foreign tax up to the treaty rate (15% for the US),
// limited to the Irish tax on the same income. Worked example: a US
// dividend of €100 paid as €85 after 15% US tax.
func TestForeignDividendWithholding(t *testing.T) {
	for _, c := range []struct {
		name     string
		rec      model.Record
		setting  string // the institution's withholding setting
		marginal int64
		gross    int64
		withheld int64 // the creditable foreign tax figure (0 = figure absent)
		tax      int64
		flag     string
		noFlag   string
	}{
		{name: "unknown: amount received, flagged", rec: foreignDiv("d", "Revolut", 8500, 0), marginal: 4000,
			gross: 8500, tax: 3400, flag: "dividends.wht-unknown.revolut"},
		{name: "US 15% at 40%", rec: foreignDiv("d", "Revolut", 8500, 0), setting: "US", marginal: 4000,
			gross: 10000, withheld: 1500, tax: 2500, noFlag: "dividends.wht-unknown"}, // 40.00 - 15.00
		{name: "US 15% at 20%", rec: foreignDiv("d", "Revolut", 8500, 0), setting: "US", marginal: 2000,
			gross: 10000, withheld: 1500, tax: 500}, // 20.00 - 15.00
		{name: "nothing withheld", rec: foreignDiv("d", "Revolut", 10000, 0), setting: "none", marginal: 4000,
			gross: 10000, tax: 4000, noFlag: "dividends.wht-unknown"},
		{name: "statement shows 30%: credit capped at the 15% treaty rate", rec: foreignDiv("d", "Broker", 7000, 3000), setting: "US", marginal: 4000,
			gross: 10000, withheld: 1500, tax: 2500, flag: "dividends.foreign.excess-wht"},
		{name: "statement shows 15%: all of it credited", rec: foreignDiv("d", "Broker", 8500, 1500), setting: "US", marginal: 4000,
			gross: 10000, withheld: 1500, tax: 2500, noFlag: "dividends.foreign.excess-wht"},
		{name: "statement shows tax, country unknown: no credit, flagged", rec: foreignDiv("d", "Broker", 7000, 3000), marginal: 2000,
			gross: 10000, tax: 2000, flag: "dividends.wht-uncredited.broker"},
		{name: "statement shows tax, setting says paid in full: no credit, flagged", rec: foreignDiv("d", "Broker", 7000, 3000), setting: "none", marginal: 4000,
			gross: 10000, tax: 4000, flag: "dividends.wht-uncredited.broker"},
		{name: "statement shows tax, country without a treaty rate: no credit, flagged", rec: foreignDiv("d", "Broker", 7000, 3000), setting: "ZZ", marginal: 4000,
			gross: 10000, tax: 4000, flag: "dividends.wht-uncredited.broker"},
		{name: "country without a treaty rate in taxfold", rec: foreignDiv("d", "Broker", 9000, 0), setting: "ZZ", marginal: 4000,
			gross: 9000, tax: 3600, flag: "dividends.wht-no-rate.broker"},
		{name: "gross-up rounds to the cent", rec: foreignDiv("d", "Revolut", 17, 0), setting: "US", marginal: 4000,
			gross: 20, withheld: 3, tax: 5}, // 0.17 / 0.85 = 0.20; tax 0.08 - 0.03
	} {
		t.Run(c.name, func(t *testing.T) {
			set := model.DefaultSettings()
			set.MarginalRateBps = c.marginal
			if c.setting != "" {
				set.DividendWithholding = map[string]string{c.rec.Institution: c.setting}
			}
			res, err := Compute(2026, []model.Record{c.rec}, nil, set)
			if err != nil {
				t.Fatal(err)
			}
			if got := fig(t, res, "dividends.foreign.gross"); got != c.gross {
				t.Errorf("gross = %d, want %d", got, c.gross)
			}
			f, ok := res.Figure("dividends.foreign.tax_withheld")
			switch {
			case c.withheld == 0 && ok:
				t.Errorf("unexpected withheld figure %v", f.Amount)
			case c.withheld != 0 && (!ok || f.Amount.Minor != c.withheld):
				t.Errorf("withheld = %v (present %v), want %d", f.Amount, ok, c.withheld)
			}
			if got := fig(t, res, "dividends.tax"); got != c.tax {
				t.Errorf("tax = %d, want %d", got, c.tax)
			}
			if c.flag != "" && !hasFlag(res, c.flag) {
				t.Errorf("missing flag %s: %+v", c.flag, res.Flags)
			}
			if c.noFlag != "" && hasFlag(res, c.noFlag) {
				t.Errorf("unexpected flag %s", c.noFlag)
			}
			if fig(t, res, "nonpaye.total") != c.gross {
				t.Errorf("the Form 11 test must use the gross dividend")
			}
		})
	}
}
