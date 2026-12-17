package ie

import (
	"fmt"
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/model"
)

// sales builds a purchase and a sale for each (date, gain in euro); a negative
// gain is a loss. Each is a different coin, so matching plays no part.
func sales(year int, in []struct {
	date string
	gain int64
}) []model.Trade {
	var out []model.Trade
	for i, s := range in {
		asset := fmt.Sprintf("C%d", i)
		const cost = 2000000
		b := trade("b"+asset, fmt.Sprintf("%d-01-02", year-1), asset, model.Buy, model.QtyScale, cost)
		x := trade("s"+asset, s.date, asset, model.Sell, model.QtyScale, cost+s.gain*100)
		b.Class, x.Class = model.ClassCrypto, model.ClassCrypto
		out = append(out, b, x)
	}
	return out
}

func TestCGTRateChange(t *testing.T) {
	type s = struct {
		date string
		gain int64
	}
	for _, c := range []struct {
		name string
		year int
		in   []s
		want int64 // CGT for the year, cents
	}{
		{"last day at 33%", 2026, []s{{"2026-10-06", 11270}}, 330000},
		{"first day at 31%", 2026, []s{{"2026-10-07", 11270}}, 310000},
		{"exemption comes off the 33% gains", 2026, []s{{"2026-06-01", 5000}, {"2026-11-02", 5000}}, 123090 + 155000},
		{"a later loss comes off the 33% gains", 2026, []s{{"2026-06-01", 5000}, {"2026-10-20", 5000}, {"2026-11-02", -2000}}, 57090 + 155000},
		{"deductions spill into the 31% gains", 2026, []s{{"2026-06-01", 1000}, {"2026-10-20", 10000}}, 301630},
		{"carried loss comes off the 33% gains", 2026, []s{{"2025-06-01", -2000}, {"2026-06-01", 5000}, {"2026-10-20", 5000}}, 57090 + 155000},
		{"2027 is 31% throughout", 2027, []s{{"2027-02-01", 11270}}, 310000},
		{"2025 is still 33%", 2025, []s{{"2025-11-01", 11270}}, 330000},
	} {
		res, err := Compute(c.year, nil, sales(c.year-1, c.in), model.DefaultSettings())
		if err != nil {
			t.Fatal(err)
		}
		if got := fig(t, res, "cgt.tax"); got != c.want {
			t.Errorf("%s: CGT = %d, want %d", c.name, got, c.want)
		}
	}
}

func TestCGTRateChangePaymentsAndSheet(t *testing.T) {
	type s = struct {
		date string
		gain int64
	}
	trades := sales(2025, []s{{"2026-06-01", 5000}, {"2026-11-02", 3000}, {"2026-12-10", 2000}})
	res, err := Compute(2026, nil, trades, model.DefaultSettings())
	if err != nil {
		t.Fatal(err)
	}
	// 3,730 at 33% and 5,000 at 31%.
	if got := fig(t, res, "cgt.tax"); got != 123090+155000 {
		t.Fatalf("CGT = %d", got)
	}
	pay := map[string]string{}
	for _, task := range res.Tasks {
		pay[task.ID] = task.Title
	}
	if pay["pay.cgt.initial"] != "Pay EUR 2160.90 CGT (gains 1 Jan to 30 Nov)" || pay["pay.cgt.later"] != "Pay EUR 620.00 CGT (December gains)" {
		t.Errorf("payments = %v", pay)
	}
	sh, err := FilingSheet(res, nil, trades, model.DefaultSettings())
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int64{}
	for _, l := range sh.Lines {
		if l.Amount != nil {
			got[l.Text] = l.Amount.Minor
		}
	}
	for text, want := range map[string]int64{
		"Net gain arising 1 January to 30 November charged at 33% (sold up to 6 October)": 373000,
		"Net gain arising 1 January to 30 November charged at 31% (sold from 7 October)":  300000,
		"Net gain arising in December charged at 31%":                                     200000,
	} {
		if got[text] != want {
			t.Errorf("%s = %d, want %d (sheet: %v)", text, got[text], want, got)
		}
	}
}
