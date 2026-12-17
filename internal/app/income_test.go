package app

import "testing"

func TestYearIncome(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	csv := "date,description,amount,currency,institution\n" +
		"2024-03-01,DIVIDEND ACME,100.00,EUR,Broker\n2025-03-01,DIVIDEND ACME,100.00,EUR,Broker\n"
	if _, err := a.Import("divs.csv", []byte(csv), ""); err != nil {
		t.Fatal(err)
	}
	for _, r := range a.S.Records() {
		if err := a.QueueKind(r.ID, "dividend_foreign"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := a.S.ApplyQueue(); err != nil {
		t.Fatal(err)
	}
	set := a.S.Settings()
	set.RateBand, set.PAYEIncomeCents = "single", 9000000
	if err := a.S.UpdateSettings(set); err != nil {
		t.Fatal(err)
	}
	check := func(year int, want int64) {
		t.Helper()
		res, err := a.Report(year)
		if err != nil {
			t.Fatal(err)
		}
		if f, ok := res.Figure("dividends.tax"); !ok || f.Amount.Minor != want {
			t.Fatalf("%d: dividend tax %+v (%v), want %d", year, f.Amount, ok, want)
		}
	}
	check(2024, 4000)
	check(2025, 4000)
	// A year on lower pay changes that year only.
	if err := a.SetYearIncome(2024, "20000", ""); err != nil {
		t.Fatal(err)
	}
	check(2024, 2000)
	check(2025, 4000)
	// A rate for one year, with the usual pay.
	if err := a.SetYearIncome(2025, "", "20"); err != nil {
		t.Fatal(err)
	}
	check(2025, 2000)
	if err := a.SetYearIncome(2024, "", ""); err != nil {
		t.Fatal(err)
	}
	check(2024, 4000)
	for _, bad := range [][2]string{{"lots", ""}, {"", "35"}} {
		if err := a.SetYearIncome(2024, bad[0], bad[1]); err == nil {
			t.Errorf("accepted %v", bad)
		}
	}
}
