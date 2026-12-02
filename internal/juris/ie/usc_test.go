package ie

import (
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/money"
)

// USC 2026 (Revenue, standard rates and thresholds): exempt at or below
// €13,000; above it 0.5% to €12,012, 2% to €28,700, 3% to €70,044, 8% above.
func TestUSCBands2026(t *testing.T) {
	r, _ := For(2026)
	for _, c := range []struct {
		name   string
		income int64
		want   int64
	}{
		{"zero", 0, 0},
		{"just below the exemption limit", 1299999, 0},
		{"on the exemption limit", 1300000, 0},
		{"just above: every euro is charged", 1300001, 6006 + 1976}, // 12,012 x 0.5% + 988.01 x 2%
		{"on the 2% band limit", 2870000, 6006 + 33376},             // + 16,688 x 2%
		{"one euro into the 3% band", 2870100, 6006 + 33376 + 3},    // + 1 x 3%
		{"€50,000 worked example", 5000000, 6006 + 33376 + 63900},   // + 21,300 x 3% = 1,032.82
		{"on the 3% band limit", 7004400, 6006 + 33376 + 124032},    // + 41,344 x 3%
		{"€100 into the 8% band", 7014400, 6006 + 33376 + 124032 + 800},
	} {
		if got := uscOn(c.income, r); got != c.want {
			t.Errorf("%s: USC on %d = %d, want %d", c.name, c.income, got, c.want)
		}
	}
	if r27, _ := For(2027); len(r27.USCBands) != 0 {
		t.Fatal("2027 USC rates are not known yet and must not be guessed")
	}
}

func TestUSCAndPRSIOnDividends(t *testing.T) {
	recs := []model.Record{{ID: "d", Date: "2026-05-01", Kind: model.KindDividendForeign, Institution: "Broker", Amount: money.New(100000, "EUR"), Withheld: money.New(0, "EUR")}}
	set := model.DefaultSettings()
	res, err := Compute(2026, recs, nil, set)
	if err != nil {
		t.Fatal(err)
	}
	if !hasFlag(res, "settings.paye-income") {
		t.Fatalf("USC needs the person's pay: %+v", res.Flags)
	}
	// PRSI: €1,000 x 4.2375% = €42.375, rounded half up to €42.38.
	if got := fig(t, res, "prsi.investment"); got != 4238 {
		t.Fatalf("PRSI = %d", got)
	}
	// Pay of €50,000 puts the dividend in the 3% band: €30.00.
	set.PAYEIncomeCents = 5000000
	if res, err = Compute(2026, recs, nil, set); err != nil {
		t.Fatal(err)
	}
	if got := fig(t, res, "usc.investment"); got != 3000 {
		t.Fatalf("USC at €50,000 pay = %d", got)
	}
	// Pay of €12,500: the dividend lifts total income over €13,000, so USC
	// becomes due on all of it: 12,012 x 0.5% + 1,488 x 2% = €89.82.
	set.PAYEIncomeCents = 1250000
	res, _ = Compute(2026, recs, nil, set)
	if got := fig(t, res, "usc.investment"); got != 8982 {
		t.Fatalf("USC crossing the exemption = %d", got)
	}
	// Deposit interest pays PRSI but no USC. Untaxed interest of €200 with
	// no dividends: PRSI €8.48 (200 x 4.2375% = 8.475), no USC figure.
	interest := []model.Record{{ID: "i", Date: "2026-03-31", Kind: model.KindInterest, Institution: "Some Bank", Amount: money.New(20000, "EUR"), Withheld: money.New(0, "EUR")}}
	set.DIRTAtSource = map[string]model.Tri{"Some Bank": model.No}
	res, _ = Compute(2026, interest, nil, set)
	if _, ok := res.Figure("usc.investment"); ok || fig(t, res, "prsi.investment") != 848 {
		t.Fatalf("interest: %+v", res.Figures)
	}
	// Not PAYE: PRSI is flagged, not estimated. 2027: no rates yet, flagged.
	set.PAYE = false
	if res, _ = Compute(2026, recs, nil, set); !hasFlag(res, "prsi.not-paye") {
		t.Fatalf("flags = %+v", res.Flags)
	}
	recs[0].Date = "2027-05-01"
	if res, _ = Compute(2027, recs, nil, set); !hasFlag(res, "usc-prsi.no-rates") {
		t.Fatalf("2027 flags = %+v", res.Flags)
	}
}
