package app

import (
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/money"
)

func TestSavingsInterest(t *testing.T) {
	e := func(c int64) money.Amount { return money.New(c, "EUR") }
	for _, c := range []struct {
		name string
		s    Savings
		asOf string
		want []int64 // cents per payment
		date []string
	}{
		// €10,000 at 3% for 365 days, paid at maturity: €300.00.
		{"fixed term at maturity", Savings{ID: "v1", Amount: e(1000000), Rate: "3", Opened: "2025-07-01", Matures: "2026-07-01", Pays: "maturity"}, "2026-12-31",
			[]int64{30000}, []string{"2026-07-01"}},
		// Not yet matured: nothing paid.
		{"before maturity", Savings{ID: "v2", Amount: e(1000000), Rate: "3", Opened: "2025-07-01", Matures: "2026-07-01", Pays: "maturity"}, "2026-06-30",
			nil, nil},
		// €5,000 at 2.4% paid quarterly over a year: 90, 91, 92 and 92 days.
		{"quarterly", Savings{ID: "v3", Amount: e(500000), Rate: "2.4", Opened: "2026-01-01", Matures: "2027-01-01", Pays: "quarterly"}, "2027-06-30",
			[]int64{2959, 2992, 3025, 3025}, []string{"2026-04-01", "2026-07-01", "2026-10-01", "2027-01-01"}},
		// Easy access paid annually, closed early: a part-year payment on closing.
		{"closed early", Savings{ID: "v4", Amount: e(200000), Rate: "2", Opened: "2025-03-01", Closed: "2026-09-01", Pays: "annually"}, "2026-12-31",
			[]int64{4000, 2016}, []string{"2026-03-01", "2026-09-01"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := SavingsInterest(c.s, c.asOf)
			if len(got) != len(c.want) {
				t.Fatalf("payments = %+v", got)
			}
			for i, r := range got {
				if r.Amount.Minor != c.want[i] || r.Date != c.date[i] || r.Kind != "interest" || r.Profile != "entered" {
					t.Errorf("payment %d = %s %s %s", i, r.Date, r.Amount, r.Kind)
				}
			}
		})
	}
}

func TestSavingsInReport(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	for _, bad := range []SavingsForm{
		{Opened: "2025-07-01", Amount: "10000", Rate: "3", Matures: "2026-07-01"},                        // no bank
		{Institution: "Raisin", Opened: "2025-07-01", Amount: "-5", Rate: "3", Matures: "2026-07-01"},    // amount
		{Institution: "Raisin", Opened: "2025-07-01", Amount: "10000", Rate: "x", Matures: "2026-07-01"}, // rate
		{Institution: "Raisin", Opened: "2025-07-01", Amount: "10000", Rate: "3"},                        // maturity missing
		{Institution: "Raisin", Opened: "2025-07-01", Amount: "10000", Rate: "3", Matures: "2025-01-01"}, // before opening
		{Institution: "Raisin", Opened: "2025-07-01", Amount: "10000", Rate: "3", Pays: "weekly", Closed: "2026-01-01"},
	} {
		if _, err := a.AddSavings(bad); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	v, err := a.AddSavings(SavingsForm{Institution: "Raisin (Example Bank AG)", Name: "12-month fixed", Opened: "2025-07-01", Amount: "€10,000", Rate: "3%", Matures: "2026-07-01", Pays: "maturity"})
	if err != nil || v.Savings == nil {
		t.Fatalf("add = %+v, %v", v, err)
	}
	res, err := a.Report(2026)
	if err != nil {
		t.Fatal(err)
	}
	// Not an Irish bank: untaxed interest, €300.00, with the estimate flagged.
	if f, ok := res.Figure("interest.untaxed"); !ok || f.Amount.Minor != 30000 || len(f.Sources) != 1 {
		t.Fatalf("interest = %+v (%v)", f, ok)
	}
	if !hasFlagPrefix(res, "savings.estimated") {
		t.Fatalf("flags = %+v", res.Flags)
	}
	ex, err := a.Explain(2026, "interest.untaxed")
	if err != nil || len(ex.Records) != 1 || ex.Records[0].KindBy != "value:"+v.ID {
		t.Fatalf("explain = %+v, %v", ex, err)
	}
	if err := a.RemoveValue(v.ID); err != nil {
		t.Fatal(err)
	}
	if res, _ = a.Report(2026); hasFlagPrefix(res, "savings.estimated") {
		t.Fatal("a removed account still counts")
	}
}
