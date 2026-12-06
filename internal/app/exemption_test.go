package app

import (
	"strings"
	"testing"
	"time"

	"github.com/CathalByrneGit/taxfold/internal/model"
)

// Worked example: 10 GAIN bought in 2025 for €1,000 (€100 each) and 5 on
// 20 May 2026 for €1,250 (€250 each). On 1 June 2026 at €300 a sale is
// matched with the May shares first (4-week rule): 5 x €50 = €250 of gain.
// That leaves €1,270 - €250 = €1,020 of the exemption, which €200 of gain
// per 2025 share uses up after 5.1 shares. So 10.1 shares can be sold tax-free.
func TestTaxFreeQty(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.Now = func() time.Time { return time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC) }
	trades := "date,asset,side,quantity,total_eur\n2025-01-10,GAIN,buy,10,1000.00\n2026-05-20,GAIN,buy,5,1250.00\n"
	if _, err := a.Import("trades.csv", []byte(trades), ""); err != nil {
		t.Fatal(err)
	}
	const want = 1010000000 // 10.1 units

	w, err := a.WhatIf(SaleForm{Asset: "GAIN", Qty: "1", Price: "300"})
	if err != nil {
		t.Fatal(err)
	}
	if w.TaxFreeQty == nil || *w.TaxFreeQty != want {
		t.Fatalf("what-if tax-free qty = %v, want %d", w.TaxFreeQty, want)
	}
	// On the boundary: 10.1 gives no tax; a little more does.
	for qty, taxed := range map[string]bool{"10.1": false, "10.11": true} {
		w, err := a.WhatIf(SaleForm{Asset: "GAIN", Qty: qty, Price: "300"})
		if err != nil {
			t.Fatal(err)
		}
		if (w.Extra.Minor > 0) != taxed {
			t.Errorf("selling %s: extra tax %d", qty, w.Extra.Minor)
		}
	}

	// The Plan shows the same once a price covering today is entered.
	if _, err := a.AddPrice(model.Price{Asset: "GAIN", From: "2026-06-01", EUR: "300"}); err != nil {
		t.Fatal(err)
	}
	p, err := a.Plan(2026)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Holdings) != 1 || p.Holdings[0].TaxFreeQty == nil || *p.Holdings[0].TaxFreeQty != want || p.Holdings[0].TaxFreeGain.Minor != 127000 {
		t.Fatalf("plan holding = %+v", p.Holdings)
	}
	var spouse bool
	for _, n := range p.ExemptionNotes {
		if n.Source == "" {
			t.Errorf("note without a source: %q", n.Text)
		}
		spouse = spouse || strings.Contains(n.Text, "spouse")
	}
	if !spouse {
		t.Error("the notes must spell out the spouse and civil partner rules")
	}

	// A loss-making price: every unit can go, and it adds room.
	w, err = a.WhatIf(SaleForm{Asset: "GAIN", Price: "50"})
	if err != nil {
		t.Fatal(err)
	}
	if w.TaxFreeQty == nil || *w.TaxFreeQty != 15*model.QtyScale {
		t.Fatalf("at a loss: %v", w.TaxFreeQty)
	}
}
