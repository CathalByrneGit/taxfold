package app

import (
	"strings"
	"testing"
	"time"

	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/money"
)

func TestPlan(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.Now = func() time.Time { return time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC) }
	trades := "date,asset,side,quantity,total_eur\n" +
		"2024-02-01,OLDS,buy,10,1000.00\n" + // a loss carried into 2026
		"2025-03-01,OLDS,sell,10,600.00\n" +
		"2025-06-01,KEEP,buy,4,400.00\n" +
		"2026-03-01,GAIN,buy,1,100.00\n" +
		"2026-05-01,GAIN,sell,1,250.00\n" + // €150 gain
		"2026-11-05,DROP,buy,2,200.00\n" +
		"2026-11-10,DROP,sell,1,80.00\n" + // €20 loss on 10 Nov
		"2026-11-12,KEEP,buy,1,90.00\n" // bought in the last 4 weeks
	if _, err := a.Import("trades.csv", []byte(trades), ""); err != nil {
		t.Fatal(err)
	}
	p, err := a.Plan(2026)
	if err != nil {
		t.Fatal(err)
	}
	// Gains 150, losses 20, carried 400: net -270. Tax-free: 270 + 1,270.
	if p.Gains.Minor != 15000 || p.Losses.Minor != 2000 || p.LossesCarried.Minor != 40000 || p.Net.Minor != -27000 || p.TaxFree.Minor != 154000 || !p.Open {
		t.Fatalf("plan = %+v", p)
	}
	if !strings.Contains(p.TaxFreeNote, "EUR 270.00 more than this year's gains") {
		t.Fatalf("note = %s", p.TaxFreeNote)
	}
	if len(p.Payments) != 2 || p.Payments[0].Due != "2026-12-15" || p.Payments[0].Past || p.Payments[1].Due != "2027-01-31" {
		t.Fatalf("payments = %+v", p.Payments)
	}
	var keep *PlanHolding
	for i := range p.Holdings {
		if p.Holdings[i].Asset == "KEEP" {
			keep = &p.Holdings[i]
		}
	}
	// KEEP: 5 shares cost €490: break-even €98; selling all tax-free up to
	// (490 + 1,540) / 5 = €406.
	if keep == nil || keep.Qty != 5*model.QtyScale || keep.BreakEven != "98.00" || keep.TaxFreeUpTo != "406.00" || len(keep.Recent) != 1 {
		t.Fatalf("KEEP = %+v", keep)
	}
	joined := strings.Join(p.Warnings, "\n")
	for _, want := range []string{
		"You bought KEEP within the last 4 weeks. A sale before 2026-12-10",
		"You sold DROP at a loss of EUR 20.00 on 2026-11-10. Buying DROP back on or before 2026-12-08",
		"You bought DROP within the last 4 weeks",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("warnings lack %q:\n%s", want, joined)
		}
	}

}

// The tax-free room below, on and above the exemption boundary.
func TestPlanExemptionBoundary(t *testing.T) {
	for _, c := range []struct {
		gain, taxFree int64 // cents
		note          string
	}{
		{100000, 27000, "use part of"},
		{127000, 0, "are above"},
		{150000, 0, "are above"},
	} {
		a, err := Open(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		a.Now = func() time.Time { return time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC) }
		csv := "date,asset,side,quantity,total_eur\n2026-01-05,X,buy,1,100.00\n" +
			"2026-06-05,X,sell,1," + money.New(10000+c.gain, "EUR").Decimal() + "\n"
		if _, err := a.Import("t.csv", []byte(csv), ""); err != nil {
			t.Fatal(err)
		}
		p, err := a.Plan(2026)
		a.Close()
		if err != nil {
			t.Fatal(err)
		}
		if p.TaxFree.Minor != c.taxFree || !strings.Contains(p.TaxFreeNote, c.note) || p.Open || !p.Payments[1].Past || p.HoldingsAsOf != "2026-12-31" {
			t.Errorf("gain %d: tax-free %d, note %q, open %v", c.gain, p.TaxFree.Minor, p.TaxFreeNote, p.Open)
		}
	}
}
