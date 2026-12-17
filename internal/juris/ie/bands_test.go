package ie

import (
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/model"
)

func TestDividendTaxFromPay(t *testing.T) {
	for _, c := range []struct {
		name      string
		band      string
		pay, want int64 // cents; a €1,000 dividend with no tax withheld
	}{
		{"well under", model.BandSingle, 2000000, 20000},
		{"ends exactly on the cut-off", model.BandSingle, 4300000, 20000},
		{"one euro over", model.BandSingle, 4300100, 20020},
		{"split in half", model.BandSingle, 4350000, 30000},
		{"starts on the cut-off", model.BandSingle, 4400000, 40000},
		{"well over", model.BandSingle, 9000000, 40000},
		{"single parent", model.BandSingleParent, 4700000, 20000},
		{"married, one income", model.BandMarriedOne, 5250000, 30000},
	} {
		set := model.DefaultSettings()
		set.RateBand, set.PAYEIncomeCents = c.band, c.pay
		res, err := Compute(2026, []model.Record{foreignDiv("d", "Broker", 100000, 0)}, nil, set)
		if err != nil {
			t.Fatal(err)
		}
		if f, ok := res.Figure("dividends.tax"); !ok || f.Amount.Minor != c.want {
			t.Errorf("%s: got %+v (%v), want %d", c.name, f.Amount, ok, c.want)
		}
	}
}

func TestDividendTaxFromPayNeedsPayAndBands(t *testing.T) {
	for _, c := range []struct {
		year int
		pay  int64
	}{{2026, 0}, {2027, 3000000}} {
		set := model.DefaultSettings()
		set.RateBand, set.PAYEIncomeCents = model.BandSingle, c.pay
		r := foreignDiv("d", "Broker", 100000, 0)
		if c.year == 2027 {
			r.Date = "2027" + r.Date[4:]
		}
		res, err := Compute(c.year, []model.Record{r}, nil, set)
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := res.Figure("dividends.tax"); ok {
			t.Errorf("%d, pay %d: estimated without what it needs", c.year, c.pay)
		}
		found := false
		for _, f := range res.Flags {
			found = found || f.ID == "settings.marginal-rate"
		}
		if !found {
			t.Errorf("%d, pay %d: no warning", c.year, c.pay)
		}
	}
}

// Deductions come off the top of income, so they save 40% only as far as
// there is income over the cut-off, and several share that room.
func TestReliefsFromPay(t *testing.T) {
	flat := []ReliefEntry{{ID: "f", Kind: ReliefFlatRate, Amount: 100000}}
	for _, c := range []struct {
		pay, want int64
	}{{3000000, 20000}, {4400000, 20000}, {4450000, 30000}, {4500000, 40000}, {9000000, 40000}} {
		r, err := ComputeReliefsBand(2026, flat, model.BandSingle, c.pay, "2026-12-06")
		if err != nil {
			t.Fatal(err)
		}
		if len(r.Lines) != 1 || r.Lines[0].Saving.Minor != c.want {
			t.Errorf("pay %d: got %+v, want %d", c.pay, r.Lines, c.want)
		}
	}
	both := append(flat, ReliefEntry{ID: "p", Kind: ReliefPension, Amount: 100000, Age: 30, Earnings: 4500000})
	r, err := ComputeReliefsBand(2026, both, model.BandSingle, 4500000, "2026-12-06")
	if err != nil {
		t.Fatal(err)
	}
	if r.Total.Minor != 60000 {
		t.Errorf("two reliefs sharing €1,000 of higher-rate income: total %d, want 60000", r.Total.Minor)
	}
}
