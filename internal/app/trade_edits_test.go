package app

import (
	"encoding/json"
	"testing"
)

func TestEditTrade(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	csv := "Symbol,Type,Quantity,Price,Value,Fees,Date\n" +
		"USDT,Buy,100,€1.00,€100.00,€0.00,\"5 Jan 2026, 09:00:00\"\n" +
		"USDT,Sell,40,€1.50,€60.00,€0.00,\"6 Mar 2026, 09:00:00\"\n"
	if _, err := a.Import("crypto.csv", []byte(csv), ""); err != nil {
		t.Fatal(err)
	}
	var sale string
	for _, tr := range a.S.Trades() {
		if tr.Side == "sell" {
			sale = tr.ID
		}
	}
	gains := func() int64 {
		t.Helper()
		r, err := a.Report(2026)
		if err != nil {
			t.Fatal(err)
		}
		f, _ := r.Figure("cgt.gains")
		return f.Amount.Minor
	}
	imported, _ := json.Marshal(a.S.Trades())
	if g := gains(); g != 2000 {
		t.Fatalf("as imported: gains %d", g)
	}

	first, err := a.EditTrade(TradeEditForm{TradeID: sale, Total: "90"})
	if err != nil {
		t.Fatal(err)
	}
	if g := gains(); g != 5000 {
		t.Fatalf("after correcting the total: gains %d", g)
	}
	second, err := a.EditTrade(TradeEditForm{TradeID: sale, Side: "exclude"})
	if err != nil {
		t.Fatal(err)
	}
	if g := gains(); g != 0 {
		t.Fatalf("left out: gains %d", g)
	}
	active := 0
	for _, v := range a.Values() {
		if v.RemovedAt == "" {
			active++
		} else if v.ID != first.ID {
			t.Fatalf("unexpected removed value %+v", v)
		}
	}
	if active != 1 {
		t.Fatalf("%d active edits, want the second to replace the first", active)
	}
	if err := a.RemoveValue(second.ID); err != nil {
		t.Fatal(err)
	}
	if g := gains(); g != 2000 {
		t.Fatalf("after undo: gains %d", g)
	}
	if now, _ := json.Marshal(a.S.Trades()); string(now) != string(imported) {
		t.Fatal("editing changed the imported trades")
	}

	for _, bad := range []TradeEditForm{
		{TradeID: "nope"},
		{TradeID: sale, Side: "gift"},
		{TradeID: sale, Qty: "lots"},
		{TradeID: sale, Total: "-5"},
		{TradeID: sale, Side: "buy"}, // changing to a buy needs a total
		{TradeID: sale, Class: "house"},
	} {
		if _, err := a.EditTrade(bad); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
}
