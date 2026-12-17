package ie

import (
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/model"
)

// Each year's USC bands against Revenue's published table, on income that
// reaches the top band, worked out by hand.
func TestEarlierYearsUSC(t *testing.T) {
	for _, c := range []struct {
		year int
		want int64 // cents of USC on €80,000
	}{
		{2022, 6006 + 18566 + 219371 + 79648}, // 0.5% of 12,012; 2% of 9,283; 4.5% of 48,749; 8% of 9,956
		{2023, 6006 + 21816 + 212058 + 79648},
		{2024, 6006 + 27496 + 177136 + 79648},
		{2025, 6006 + 30740 + 127986 + 79648},
	} {
		r, err := For(c.year)
		if err != nil {
			t.Fatal(err)
		}
		if got := uscOn(8000000, r); got < c.want-2 || got > c.want+2 {
			t.Errorf("%d: USC on €80,000 = %d, want %d", c.year, got, c.want)
		}
		if got := uscOn(1300000, r); got != 0 {
			t.Errorf("%d: USC at the exemption threshold = %d, want 0", c.year, got)
		}
	}
}

func TestEarlierYearsRateBands(t *testing.T) {
	for year, cutoff := range map[int]int64{2022: 3680000, 2023: 4000000, 2024: 4200000, 2025: 4400000} {
		r, _ := For(year)
		b := r.Bands
		if got := b.incomeTaxOn(cutoff-100000, 100000, model.BandSingle); got != 20000 {
			t.Errorf("%d: €1,000 ending on the cut-off = %d, want 20000", year, got)
		}
		if got := b.incomeTaxOn(cutoff, 100000, model.BandSingle); got != 40000 {
			t.Errorf("%d: €1,000 starting on the cut-off = %d, want 40000", year, got)
		}
		if r.CGTRate.Value != 3300 || r.ExitTaxRate.Value != 4100 {
			t.Errorf("%d: CGT %d, exit tax %d", year, r.CGTRate.Value, r.ExitTaxRate.Value)
		}
	}
}

// USC is estimated without a PRSI rate, and the missing PRSI is said out loud.
func TestEarlierYearsNoPRSI(t *testing.T) {
	set := model.DefaultSettings()
	set.PAYE, set.PAYEIncomeCents = true, 3000000
	d := foreignDiv("d", "Broker", 100000, 0)
	d.Date = "2024" + d.Date[4:]
	res, err := Compute(2024, []model.Record{d}, nil, set)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := res.Figure("usc.investment"); !ok {
		t.Error("no USC estimate")
	}
	if _, ok := res.Figure("prsi.investment"); ok {
		t.Error("PRSI estimated with no sourced rate")
	}
	if !hasFlag(res, "usc-prsi.no-prsi") {
		t.Errorf("no warning about PRSI: %+v", res.Flags)
	}
}
