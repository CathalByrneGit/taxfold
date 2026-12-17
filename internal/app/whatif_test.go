package app

import (
	"strings"
	"testing"
	"time"
)

func TestWhatIf(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.Now = func() time.Time { return time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC) }
	trades := "date,asset,side,quantity,total_eur,class,isin\n" +
		"2025-01-10,GAIN,buy,10,1000.00,,\n" +
		"2026-05-20,GAIN,buy,5,1250.00,,\n" +
		"2025-02-01,ETF,buy,10,1000.00,fund,IE00B4L5Y983\n"
	if _, err := a.Import("trades.csv", []byte(trades), ""); err != nil {
		t.Fatal(err)
	}
	stored := len(a.S.Trades())

	for _, c := range []struct {
		name                  string
		form                  SaleForm
		gain, extra, cost     int64
		due, note, firstLotOn string
	}{
		// 10 bought 2025 for €1,000 at €100 each; 5 bought 20 May 2026 for €1,250.
		// Selling 5 on 1 June: the 4-week rule matches the May shares first.
		// Proceeds 5 x €300 = €1,500, cost €1,250, gain €250: within the €1,270 exemption.
		{"four-week rule", SaleForm{Asset: "gain", Qty: "5", Price: "300"}, 25000, 0, 125000, "", "within 4 weeks", "2026-05-20"},
		// Selling all 15 at €300 = €4,500, cost €2,250: gain €2,250.
		// Tax (€2,250 - €1,270) x 33% = €323.40, due 15 December (sold before 1 December).
		{"above exemption", SaleForm{Asset: "GAIN", Price: "300"}, 225000, 32340, 225000, "2026-12-15", "Part of the gain", ""},
		// The same sale in December is taxed at 31% (the rate from 7 October 2026),
		// €303.80, and paid by 31 January.
		{"december", SaleForm{Asset: "GAIN", Total: "4500", Date: "2026-12-10"}, 225000, 30380, 225000, "2027-01-31", "", ""},
		// A loss: 10 at €50 = €500 against the 2025 lot's €1,000 (first in, first out; the May buy is
		// outside the 4 weeks): a €500 loss with no other gains, so it carries forward.
		{"loss", SaleForm{Asset: "GAIN", Qty: "10", Price: "50", Date: "2026-08-01"}, -50000, 0, 100000, "", "carry forward", ""},
		// A fund: exit tax at 38% (2026) on the €500 gain, no exemption; due with Form 11.
		{"fund", SaleForm{Asset: "ETF", Price: "150"}, 50000, 19000, 100000, "2027-10-31", "exit tax", "2025-02-01"},
	} {
		t.Run(c.name, func(t *testing.T) {
			w, err := a.WhatIf(c.form)
			if err != nil {
				t.Fatal(err)
			}
			if w.Gain.Minor != c.gain || w.Extra.Minor != c.extra || w.Cost.Minor != c.cost || w.Due != c.due {
				t.Errorf("gain %d extra %d cost %d due %q; want %d %d %d %q", w.Gain.Minor, w.Extra.Minor, w.Cost.Minor, w.Due, c.gain, c.extra, c.cost, c.due)
			}
			if c.note != "" && !strings.Contains(strings.Join(w.Notes, " "), c.note) {
				t.Errorf("notes %q lack %q", w.Notes, c.note)
			}
			if c.firstLotOn != "" && (len(w.Lots) == 0 || w.Lots[0].Date != c.firstLotOn) {
				t.Errorf("lots %+v, want the first on %s", w.Lots, c.firstLotOn)
			}
			var q, cost int64
			for _, l := range w.Lots {
				q, cost = q+l.Qty, cost+l.Cost.Minor
			}
			if q != w.Qty || cost != w.Cost.Minor {
				t.Errorf("lots add up to %d units costing %d; the sale is %d costing %d", q, cost, w.Qty, w.Cost.Minor)
			}
			if w.Notice == "" || len(w.Rules) == 0 {
				t.Error("notice and rules are required")
			}
		})
	}

	for _, bad := range []SaleForm{
		{Asset: "NOPE", Price: "1"},
		{Asset: "GAIN", Qty: "16", Price: "1"},
		{Asset: "GAIN", Price: "1", Total: "10"},
		{Asset: "GAIN"},
		{Asset: "GAIN", Price: "1", Date: "01/06/2026"},
		{Asset: "GAIN", Qty: "-1", Price: "1"},
	} {
		if _, err := a.WhatIf(bad); err == nil {
			t.Errorf("%+v: want an error", bad)
		}
	}
	if len(a.S.Trades()) != stored {
		t.Fatal("a what-if must store nothing")
	}
}
