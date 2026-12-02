package app

import (
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/money"
	"github.com/CathalByrneGit/taxfold/internal/store/storetest"
)

func TestPricesValueRewards(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if _, err := a.Import("crypto.csv", storetest.Fixture(t, "revolut_crypto_2026.csv"), ""); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []model.Price{
		{Asset: "", From: "2026-01-01", EUR: "1"},
		{Asset: "EXC", From: "2026-13-01", EUR: "1"},
		{Asset: "EXC", From: "2026-02-01", To: "2026-01-01", EUR: "1"},
		{Asset: "EXC", From: "2026-01-01", EUR: "0"},
		{Asset: "EXC", From: "2026-01-01", EUR: "1e3"},
	} {
		if _, err := a.AddPrice(bad); err == nil {
			t.Errorf("AddPrice(%+v) accepted", bad)
		}
	}
	v, err := a.AddPrice(model.Price{Asset: "exc", From: "2026-01-01", To: "2026-06-30", EUR: "€10"})
	if err != nil || v.ID != "v1" || v.Price.Asset != "EXC" || v.Price.EUR != "10" {
		t.Fatalf("add = %+v, %v", v, err)
	}
	if _, err := a.AddPrice(model.Price{Asset: "EXC", From: "2026-06-30", To: "2026-12-31", EUR: "12"}); err == nil {
		t.Fatal("overlapping price accepted")
	}
	if _, err := a.AddPrice(model.Price{Asset: "EXC", From: "2026-07-01", To: "2026-12-31", EUR: "12"}); err != nil {
		t.Fatal(err)
	}
	if err := a.SetRewardsIncome("yes"); err != nil {
		t.Fatal(err)
	}
	res, err := a.Report(2026)
	if err != nil {
		t.Fatal(err)
	}
	// 0.01 EXC on 6 Jan at €10 = €0.10; 0.5 EXC on 14 Sep at €12 = €6.00.
	if f, ok := res.Figure("income.crypto_rewards"); !ok || f.Amount.Minor != 610 {
		t.Fatalf("reward income = %+v (%v)", f, ok)
	}
	found := false
	for _, r := range res.Rules {
		found = found || r.ID == "input.prices" && r.Value == 2
	}
	if !found {
		t.Fatalf("rules lack input.prices: %+v", res.Rules)
	}
	// Removing a price keeps it listed and stops using it.
	if err := a.RemoveValue("v1"); err != nil {
		t.Fatal(err)
	}
	if vs := a.Values(); len(vs) != 2 || vs[0].RemovedAt == "" {
		t.Fatalf("values = %+v", vs)
	}
	if res, _ = a.Report(2026); !hasFlagPrefix(res, "crypto.rewards.") {
		t.Fatal("an unvalued reward must be flagged again")
	}
	if err := a.SetRewardsIncome("maybe"); err == nil {
		t.Fatal("bad decision accepted")
	}
	if err := a.SetPAYEIncome("€55,000.00"); err != nil || a.S.Settings().PAYEIncomeCents != 5500000 {
		t.Fatalf("pay = %d, %v", a.S.Settings().PAYEIncomeCents, err)
	}
	if err := a.SetPAYEIncome("lots"); err == nil {
		t.Fatal("bad pay accepted")
	}
	if err := a.SetPAYEIncome(""); err != nil || a.S.Settings().PAYEIncomeCents != 0 {
		t.Fatal("empty pay must clear it")
	}
}

func TestReorgResolvesMerger(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	csv := "Date,Ticker,Type,Quantity,Price per share,Total Amount,Currency,FX Rate\n" +
		"2025-01-10T10:00:00.000001Z,OLDCO,BUY - MARKET,2,EUR 50,EUR 100,EUR,1\n" +
		"2026-11-17T16:25:52.267066Z,OLDCO,MERGER - CASH,,,EUR 90.00,EUR,1\n" +
		"2026-11-17T16:25:52.372291Z,NEWCO,MERGER - STOCK,0.5,,EUR 0,EUR,1\n" +
		"2026-11-17T16:25:52.432787Z,OLDCO,MERGER - STOCK,-2,,EUR 0,EUR,1\n"
	if _, err := a.Import("merger.csv", []byte(csv), ""); err != nil {
		t.Fatal(err)
	}
	e := func(c int64) money.Amount { return money.New(c, "EUR") }
	if _, err := a.AddReorg(model.Reorg{Date: "2026-11-17", From: "OLDCO", To: "OLDCO", ToQty: model.QtyScale, New: e(100)}); err == nil {
		t.Fatal("same old and new accepted")
	}
	if _, err := a.AddReorg(model.Reorg{Date: "2026-11-17", From: "OLDCO", To: "NEWCO", ToQty: model.QtyScale / 2}); err == nil {
		t.Fatal("missing market value accepted")
	}
	// NEWCO worth €30, cash €90: the cash takes 90/120 of the €100 cost.
	v, err := a.AddReorg(model.Reorg{Date: "2026-11-17", From: "OLDCO", To: "NEWCO", ToQty: model.QtyScale / 2, New: e(3000), Cash: e(9000), Note: "broker notice"})
	if err != nil {
		t.Fatal(err)
	}
	q := a.S.Queue()
	if len(q) != 1 || q[0].To != model.KindProceeds || q[0].By != "value:"+v.ID {
		t.Fatalf("queue = %+v", q)
	}
	res, err := a.Report(2026)
	if err != nil {
		t.Fatal(err)
	}
	var cash *struct{ cost, gain int64 }
	for _, d := range res.Disposals {
		if d.TradeID == v.ID {
			cash = &struct{ cost, gain int64 }{d.Cost.Minor, d.Gain.Minor}
		}
	}
	if cash == nil || cash.cost != 7500 || cash.gain != 1500 || hasFlagPrefix(res, "cgt.action.") {
		t.Fatalf("cash part = %+v, flags %+v", cash, res.Flags)
	}
	if _, err := a.AddReorg(model.Reorg{Date: "2026-11-17", From: "OLDCO", To: "NEWCO", ToQty: 1, New: e(1)}); err == nil {
		t.Fatal("second resolution of the same merger accepted")
	}
}
