package app

import (
	"strings"
	"testing"
)

func TestEnteredRatesFillAGap(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if _, err := a.Import("d.csv", []byte("date,description,amount,currency\n2027-05-01,Dividend EXAMPLE CORP,1000.00,EUR\n"), ""); err != nil {
		t.Fatal(err)
	}
	if err := a.SetPAYEIncome("50000"); err != nil {
		t.Fatal(err)
	}
	good := RatesForm{Year: 2027, USCExempt: "13000", USCBands: "12012:0.5, 28700:2, 70044:3, :8", PRSI: "4.35", Source: "https://www.revenue.ie/en/jobs-and-pensions/usc/standard-rates-thresholds.aspx"}
	for _, bad := range []RatesForm{
		{Year: 2026, USCExempt: good.USCExempt, USCBands: good.USCBands, PRSI: good.PRSI, Source: good.Source},  // taxfold has 2026
		{Year: 2027, USCExempt: good.USCExempt, USCBands: good.USCBands, PRSI: good.PRSI, Source: "revenue.ie"}, // not a link
		{Year: 2027, USCExempt: good.USCExempt, USCBands: "12012:0.5, 10000:2, :8", PRSI: good.PRSI, Source: good.Source},
		{Year: 2027, USCExempt: good.USCExempt, USCBands: "12012:0.5, 28700:2, 70044:3, 90000:8", PRSI: good.PRSI, Source: good.Source},
		{Year: 2027, USCExempt: good.USCExempt, USCBands: good.USCBands, PRSI: "4.12345", Source: good.Source},
		{Year: 2027, USCExempt: "x", USCBands: good.USCBands, PRSI: good.PRSI, Source: good.Source},
	} {
		if _, err := a.AddRates(bad); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	res, err := a.Report(2027)
	if err != nil {
		t.Fatal(err)
	}
	if !hasFlagPrefix(res, "usc-prsi.no-rates") {
		t.Fatalf("before: %+v", res.Flags)
	}
	v, err := a.AddRates(good)
	if err != nil || v.Rates == nil || !strings.Contains(v.Summary, "PRSI on unearned income 4.35%") {
		t.Fatalf("add = %+v, %v", v, err)
	}
	if _, err := a.AddRates(good); err == nil {
		t.Fatal("a second entry for the same year accepted")
	}
	if res, err = a.Report(2027); err != nil {
		t.Fatal(err)
	}
	// €1,000 dividend on €50,000 pay: USC 3% = €30.00; PRSI 4.35% = €43.50.
	usc, ok1 := res.Figure("usc.investment")
	prsi, ok2 := res.Figure("prsi.investment")
	if !ok1 || !ok2 || usc.Amount.Minor != 3000 || prsi.Amount.Minor != 4350 || hasFlagPrefix(res, "usc-prsi.no-rates") {
		t.Fatalf("usc %+v prsi %+v flags %+v", usc, prsi, res.Flags)
	}
	cited := false
	for _, r := range res.Rules {
		cited = cited || strings.HasPrefix(r.ID, "input."+v.ID+".prsi") && r.Source == good.Source && strings.Contains(r.Label, "entered by you")
	}
	if !cited {
		t.Fatalf("rules lack the entered PRSI rate: %+v", res.Rules)
	}
}
