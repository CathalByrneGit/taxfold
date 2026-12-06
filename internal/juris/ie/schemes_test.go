package ie

import (
	"strings"
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/money"
)

func scheme(id, date string, s model.Scheme, qty, marketValue, paid int64) model.Trade {
	t := trade(id, date, "EXCO", model.Buy, qty*model.QtyScale, marketValue)
	p := money.New(paid, "EUR")
	t.Scheme, t.Paid = s, &p
	return t
}

func TestRevenueSchemeExamples(t *testing.T) {
	// Revenue's RSU example: 600 shares vest at €70, €42,000 taxed through
	// payroll, nothing paid. Revenue's ESPP example (Lucy): bought at €46
	// (85% of €54), worth €60 on the day: €14 a share taxed, CGT cost €60.
	// Here 100 ESPP shares, and all 700 later sold at €75.
	trades := []model.Trade{
		scheme("rsu", "2026-03-16", model.SchemeRSU, 600, 4200000, 0),
		scheme("espp", "2026-06-30", model.SchemeESPP, 100, 600000, 460000),
		trade("s", "2026-10-01", "EXCO", model.Sell, 700*model.QtyScale, 5250000),
	}
	r, err := Compute(2026, nil, trades, model.Settings{})
	if err != nil {
		t.Fatal(err)
	}
	// Payroll: €42,000 + 100 x €14 = €43,400; not declared again.
	if got := fig(t, r, "shares.scheme.payroll"); got != 4340000 {
		t.Errorf("payroll = %d", got)
	}
	// Cost is the market value (€42,000 + €6,000), not what was paid: the
	// gain is €52,500 - €48,000 = €4,500.
	if got := fig(t, r, "cgt.gains"); got != 450000 {
		t.Errorf("gain = %d", got)
	}
	if f, _ := r.Figure("shares.scheme.payroll"); f.Form != "" || strings.Contains(f.Note, "sell-to-cover") {
		t.Errorf("figure = %+v", f)
	}
	if !citesRule(r, "ie.cgt.scheme.cost") {
		t.Error("scheme cost rule not listed")
	}
}

func TestSellToCover(t *testing.T) {
	// 313 of 600 vested shares sold the same day to pay the tax, €10 fees:
	// matched with the day's shares (s581), a €10 loss.
	trades := []model.Trade{
		trade("old", "2025-01-10", "EXCO", model.Buy, 100*model.QtyScale, 100000), // €10 a share, matched first under FIFO
		scheme("rsu", "2026-03-16", model.SchemeRSU, 600, 4200000, 0),
		trade("cover", "2026-03-16", "EXCO", model.Sell, 313*model.QtyScale, 2190000),
	}
	r, err := Compute(2026, nil, trades, model.Settings{})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Disposals) != 1 || r.Disposals[0].Cost.Minor != 2191000 || r.Disposals[0].Gain.Minor != -1000 {
		t.Fatalf("disposals = %+v", r.Disposals)
	}
	f, _ := r.Figure("shares.scheme.payroll")
	if !strings.Contains(f.Note, "313 shares sold on a vesting day (sell-to-cover)") {
		t.Errorf("note = %s", f.Note)
	}
}

func TestZeroCostSharesFlagged(t *testing.T) {
	free := trade("free", "2026-03-16", "EXCO", model.Buy, 10*model.QtyScale, 0)
	paid := trade("paid", "2026-03-16", "EXCO", model.Buy, 10*model.QtyScale, 1)
	coin := trade("coin", "2026-03-16", "BTC", model.Buy, model.QtyScale, 0)
	coin.Class = model.ClassCrypto
	vested := scheme("rsu", "2026-03-16", model.SchemeRSU, 10, 70000, 0)
	for _, c := range []struct {
		tr   model.Trade
		flag bool
	}{{free, true}, {paid, false}, {coin, false}, {vested, false}} {
		r, err := Compute(2026, nil, []model.Trade{c.tr}, model.Settings{})
		if err != nil {
			t.Fatal(err)
		}
		if got := hasFlag(r, "shares.zero-cost."); got != c.flag {
			t.Errorf("%s: flag = %v", c.tr.ID, got)
		}
	}
	// A year with no scheme shares cites no scheme rule.
	r, _ := Compute(2026, nil, []model.Trade{paid}, model.Settings{})
	if citesRule(r, "ie.cgt.scheme.cost") || hasFigure(r, "shares.scheme.payroll") {
		t.Error("scheme rule or figure without scheme shares")
	}
}

func citesRule(r *Result, id string) bool {
	for _, v := range r.Rules {
		if v.ID == id {
			return true
		}
	}
	return false
}

func hasFigure(r *Result, id string) bool {
	_, ok := r.Figure(id)
	return ok
}
