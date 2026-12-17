package app

import (
	"testing"
	"time"
)

// Two sales that each fit inside the €1,270 exemption on their own do not
// both fit: together they must be taxed on the excess.
func TestWhatIfManySharesOneExemption(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.Now = func() time.Time { return time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC) }
	csv := "Symbol,Type,Quantity,Price,Value,Fees,Date\n" +
		"AAA,Buy,10,€10.00,€100.00,€0.00,\"5 Jan 2026, 09:00:00\"\n" +
		"BBB,Buy,10,€10.00,€100.00,€0.00,\"5 Jan 2026, 09:00:00\"\n"
	if _, err := a.Import("crypto.csv", []byte(csv), ""); err != nil {
		t.Fatal(err)
	}
	aaa := SaleForm{Asset: "AAA", Price: "110"} // gain 1,000
	bbb := SaleForm{Asset: "BBB", Price: "110"} // gain 1,000
	for _, one := range []SaleForm{aaa, bbb} {
		w, err := a.WhatIfMany("", []SaleForm{one})
		if err != nil || w.Extra.Minor != 0 {
			t.Fatalf("%s alone: %+v, %v", one.Asset, w, err)
		}
	}
	w, err := a.WhatIfMany("", []SaleForm{aaa, bbb})
	if err != nil {
		t.Fatal(err)
	}
	// (2,000 - 1,270) at 33%.
	if w.Gain.Minor != 200000 || w.Extra.Minor != 24090 || len(w.Sales) != 2 {
		t.Fatalf("together: %+v", w)
	}
	if n := len(a.S.Trades()); n != 2 {
		t.Fatalf("a what-if stored a trade: %d trades", n)
	}
	for name, forms := range map[string][]SaleForm{
		"none":      {},
		"twice":     {aaa, aaa},
		"not held":  {{Asset: "ZZZ", Price: "1"}},
		"too many":  {{Asset: "AAA", Qty: "11", Price: "1"}},
		"no price":  {{Asset: "AAA"}},
		"bad price": {{Asset: "AAA", Price: "cheap"}},
	} {
		if _, err := a.WhatIfMany("", forms); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// A coin only ever earned (staking, learn rewards) was never bought, but it is
// held and can be sold.
func TestWhatIfRewardOnlyHolding(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.Now = func() time.Time { return time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC) }
	csv := "Symbol,Type,Quantity,Price,Value,Fees,Date\n" +
		"VVV,Reward,40,€0.01,€0.00,€0.00,\"5 Jan 2026, 09:00:00\"\n"
	if _, err := a.Import("crypto.csv", []byte(csv), ""); err != nil {
		t.Fatal(err)
	}
	if _, err := a.WhatIfMany("", []SaleForm{{Asset: "VVV", Price: "1"}}); err != nil {
		t.Errorf("several: %v", err)
	}
	if _, err := a.WhatIf(SaleForm{Asset: "VVV", Price: "1"}); err != nil {
		t.Errorf("one: %v", err)
	}
}
