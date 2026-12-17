package app

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/CathalByrneGit/taxfold/internal/ingest"
	"github.com/CathalByrneGit/taxfold/internal/juris/ie"
	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/money"
)

// SaleForm is a sale the person is considering. Price is per unit in euro,
// after fees; Total (the whole proceeds after fees) can be given instead.
type SaleForm struct {
	Asset string `json:"asset"`
	Qty   string `json:"qty"` // empty: the whole holding
	Price string `json:"price"`
	Total string `json:"total"`
	Date  string `json:"date"` // empty: today
}

// WhatIf is what a considered sale would do, worked out by the same
// computation as the report with the sale added. Nothing is stored.
type WhatIf struct {
	Year     int              `json:"year"`
	Date     string           `json:"date"`
	Asset    string           `json:"asset"`
	Name     string           `json:"name,omitempty"` // the broker's name for it, when Asset is an ISIN
	Class    model.AssetClass `json:"class"`
	Regime   string           `json:"regime"` // "cgt" or "exit_tax"
	Qty      int64            `json:"qty"`
	Held     int64            `json:"held"` // units held before the sale
	Proceeds money.Amount     `json:"proceeds"`
	Cost     money.Amount     `json:"cost"`
	Gain     money.Amount     `json:"gain"`
	// Lots are the purchases the sale is matched with, in matching order.
	Lots []WhatIfLot `json:"lots"`
	// RestrictedLoss is the part of a loss the 4-week rule would restrict
	// because the same shares were bought soon after (s581(3)).
	RestrictedLoss money.Amount `json:"restricted_loss"`
	TaxBefore      money.Amount `json:"tax_before"` // the year's CGT (or exit tax on fund sales) without the sale
	TaxAfter       money.Amount `json:"tax_after"`
	Extra          money.Amount `json:"extra"` // what the sale adds
	Due            string       `json:"due"`
	DueSource      string       `json:"due_source"`
	// TaxFreeQty is, for shares and crypto, the most units that could be
	// sold at the same price and date with no extra CGT.
	TaxFreeQty *int64   `json:"tax_free_qty,omitempty"`
	Notes      []string `json:"notes"`
	Rules      []string `json:"rules"`
	Notice     string   `json:"notice"`
}

// WhatIfLot is the part of one purchase a considered sale uses: units and
// their share of the purchase's cost.
type WhatIfLot struct {
	TradeID string       `json:"trade_id"`
	Date    string       `json:"date"`
	Qty     int64        `json:"qty"`
	Cost    money.Amount `json:"cost"`
}

// whatIfID marks the considered sale inside the computation.
const whatIfID = "whatif"

// WhatIf works out the tax on a sale the person is considering.
func (a *App) WhatIf(f SaleForm) (*WhatIf, error) {
	asset := strings.TrimSpace(f.Asset)
	if asset == "" {
		return nil, errors.New("what if: name the holding to sell")
	}
	date := strings.TrimSpace(f.Date)
	if date == "" {
		date = a.now().Format(model.DateLayout)
	}
	t, err := time.Parse(model.DateLayout, date)
	if err != nil {
		return nil, fmt.Errorf("what if: date %q: want YYYY-MM-DD", date)
	}
	year := t.Year()
	rules, err := ie.For(year)
	if err != nil {
		return nil, fmt.Errorf("what if: %w", err)
	}

	// The asset's class and ISIN come from its purchases.
	var class model.AssetClass
	var isin string
	var bought bool
	for _, tr := range a.trades() {
		if strings.EqualFold(tr.Asset, asset) && (tr.Side == model.Buy || tr.Side == model.Reward) {
			asset, class, isin, bought = tr.Asset, tr.Class, tr.ISIN, true
		}
	}
	if !bought {
		return nil, fmt.Errorf("what if: no purchases of %q imported", asset)
	}
	if class == "" {
		class = model.ClassShare
	}
	before, err := a.Report(year)
	if err != nil {
		return nil, err
	}
	// Units held: the computation's holdings for shares and crypto (it
	// follows splits, renames and rewards); funds have only buys and sells.
	var held int64
	if class == model.ClassFund {
		held = a.fundHeldOn(asset, date)
	} else {
		for _, h := range before.Holdings {
			if h.Asset == asset {
				held = h.Qty
			}
		}
	}
	if held <= 0 {
		return nil, fmt.Errorf("what if: taxfold shows no %s held", asset)
	}
	qty := held
	if strings.TrimSpace(f.Qty) != "" {
		if qty, err = ingest.ParseQty(f.Qty); err != nil || qty <= 0 {
			return nil, fmt.Errorf("what if: quantity %q: want a positive number", f.Qty)
		}
	}
	if qty > held {
		return nil, fmt.Errorf("what if: taxfold shows %s %s held, fewer than %s", qtyStr(held), asset, qtyStr(qty))
	}
	var total money.Amount
	switch p, tot := strings.TrimSpace(f.Price), strings.TrimSpace(f.Total); {
	case p != "" && tot != "":
		return nil, errors.New("what if: give a price per unit or a total, not both")
	case p != "":
		if total, err = money.Times(qty, model.QtyScale, p, "EUR"); err != nil {
			return nil, fmt.Errorf("what if: price %q: %w", p, err)
		}
	case tot != "":
		if total, err = money.Parse(tot, "EUR"); err != nil || total.Minor < 0 {
			return nil, fmt.Errorf("what if: total %q: want an amount in euro", tot)
		}
	default:
		return nil, errors.New("what if: give the price per unit (after fees) or the total you would receive")
	}

	sale := model.Trade{ID: whatIfID, Date: date, Asset: asset, Side: model.Sell, Qty: qty, Total: total, Class: class, ISIN: isin}
	after, err := a.report(year, sale)
	if err != nil {
		return nil, err
	}

	w := &WhatIf{Year: year, Date: date, Asset: asset, Class: class, Regime: "cgt", Qty: qty, Held: held, Proceeds: total,
		Lots: []WhatIfLot{}, RestrictedLoss: money.New(0, "EUR"), Notes: []string{}, Notice: ie.Notice}
	// The part of each purchase the sale uses: for shares and crypto, what
	// the sale takes out of the computation's holdings (exact, whatever the
	// matching rule); funds are first in, first out, replayed here.
	taken := func(ids []string, beforeLots, afterLots []ie.HoldingLot) {
		left := map[string]ie.HoldingLot{}
		for _, l := range afterLots {
			left[l.TradeID] = l
		}
		lotOf := map[string]ie.HoldingLot{}
		for _, l := range beforeLots {
			lotOf[l.TradeID] = l
		}
		for _, id := range ids {
			b, ok := lotOf[id]
			if !ok {
				continue
			}
			l := left[id]
			w.Lots = append(w.Lots, WhatIfLot{TradeID: id, Date: b.Date, Qty: b.Qty - l.Qty, Cost: money.New(b.Cost.Minor-l.Cost.Minor, "EUR")})
		}
	}
	lotsOf := func(r *ie.Result) []ie.HoldingLot {
		for _, h := range r.Holdings {
			if h.Asset == asset {
				return h.Lots
			}
		}
		return nil
	}
	taxID := "cgt.tax"
	if class == model.ClassFund {
		w.Regime, taxID = "exit_tax", "funds.gains.tax"
		for _, d := range after.FundDisposals {
			if d.TradeID == whatIfID {
				w.Cost, w.Gain = d.Cost, d.Gain
				taken(d.Lots, a.fundLots(asset, date, nil), a.fundLots(asset, date, &sale))
			}
		}
		dl := ie.DeadlineFor(year, "form11.payfile")
		w.Due, w.DueSource = dl.Date, dl.Source
		w.Rules = []string{exitRateRule(after)}
		w.Notes = append(w.Notes, "Funds and ETFs are taxed under exit tax: no annual exemption, and a loss cannot be set against any gain.")
	} else {
		for _, d := range after.Disposals {
			if d.TradeID == whatIfID {
				w.Cost, w.Gain, w.RestrictedLoss = d.Cost, d.Gain, d.RestrictedLoss
				taken(d.Lots, lotsOf(before), lotsOf(after))
				key := "cgt.pay.initial"
				if d.Period == "later" {
					key = "cgt.pay.later"
				}
				dl := ie.DeadlineFor(year, key)
				w.Due, w.DueSource = dl.Date, dl.Source
			}
		}
		w.Rules = []string{rules.CGTRateOn(date).ID, rules.CGTExemption.ID, rules.ShareWindowDays.ID}
	}
	tax := func(r *ie.Result) money.Amount {
		if f, ok := r.Figure(taxID); ok {
			return f.Amount
		}
		return money.New(0, "EUR")
	}
	w.TaxBefore, w.TaxAfter = tax(before), tax(after)
	w.Extra = money.New(w.TaxAfter.Minor-w.TaxBefore.Minor, "EUR")
	for _, fl := range after.Flags {
		if strings.HasSuffix(fl.ID, ".unmatched."+whatIfID) {
			return nil, fmt.Errorf("what if: on %s taxfold has purchases for fewer than %s %s", date, qtyStr(qty), asset)
		}
		if strings.HasSuffix(fl.ID, "."+whatIfID) {
			w.Notes = append(w.Notes, fl.Message)
		}
	}
	if w.Regime == "cgt" {
		w.Notes = append(w.Notes, a.whatIfNotes(w, rules)...)
		for _, h := range before.Holdings {
			if h.Asset != asset {
				continue
			}
			g, _ := before.Figure("cgt.gains")
			l, _ := before.Figure("cgt.losses")
			room := max(0, rules.CGTExemption.Value-(g.Amount.Minor-l.Amount.Minor-before.LossesCarried.Minor))
			price := fmt.Sprintf("%d/%d", total.Minor*(model.QtyScale/100), qty)
			if q, _, ok := a.taxFreeQty(year, h, price, date, room, w.TaxBefore.Minor); ok {
				w.TaxFreeQty = &q
			}
		}
	}
	if w.Extra.Minor == 0 {
		w.Due = "" // nothing to pay; the sale still goes on the return
	}
	w.Notes = append(w.Notes, fmt.Sprintf("The sale goes on your %d return whether or not tax is due on it.", year))
	return w, nil
}

func (a *App) whatIfNotes(w *WhatIf, rules ie.Rules) []string {
	var notes []string
	window := int(rules.ShareWindowDays.Value)
	t, _ := time.Parse(model.DateLayout, w.Date)
	since := t.AddDate(0, 0, -window).Format(model.DateLayout)
	if w.Class != model.ClassCrypto {
		for _, l := range w.Lots {
			if l.Date >= since && l.Date <= w.Date {
				notes = append(notes, fmt.Sprintf("Shares bought on %s, within 4 weeks before the sale, are matched first, latest first, not your oldest ones (TCA 1997 s581).", l.Date))
				break
			}
		}
		if w.Gain.Minor < 0 && w.RestrictedLoss.Minor == 0 {
			notes = append(notes, fmt.Sprintf("Buying %s back on or before %s would restrict this loss: it could then only be used against a gain on the shares bought back (TCA 1997 s581).",
				w.Asset, t.AddDate(0, 0, window).Format(model.DateLayout)))
		}
	}
	switch {
	case w.Gain.Minor > 0 && w.Extra.Minor == 0:
		notes = append(notes, "The gain is covered by this year's annual exemption and losses, so no tax is due on it.")
	case w.Gain.Minor > 0 && w.Extra.Minor < w.Gain.MulRate(rules.CGTRateOn(w.Date).Value).Minor:
		notes = append(notes, "Part of the gain is covered by this year's annual exemption and losses.")
	case w.Gain.Minor < 0 && w.Extra.Minor < 0:
		notes = append(notes, "The loss reduces the CGT on your other gains this year.")
	case w.Gain.Minor < 0:
		notes = append(notes, "Your other gains this year are already covered, so the loss would carry forward to later years.")
	}
	return notes
}

// fundLots replays a fund's buys and sells to the end of date, first in,
// first out, with an extra sale last: what is left of each purchase. Cost
// is shared out per unit as the exit-tax computation does.
func (a *App) fundLots(asset, date string, extra *model.Trade) []ie.HoldingLot {
	trades := []model.Trade{}
	for _, tr := range a.trades() {
		if tr.Asset == asset && tr.Date <= date && (tr.Side == model.Buy || tr.Side == model.Sell) {
			trades = append(trades, tr)
		}
	}
	sort.SliceStable(trades, func(i, j int) bool { return trades[i].Date < trades[j].Date })
	if extra != nil {
		trades = append(trades, *extra)
	}
	var lots []ie.HoldingLot
	for _, tr := range trades {
		if tr.Side == model.Buy {
			lots = append(lots, ie.HoldingLot{TradeID: tr.ID, Date: tr.Date, Qty: tr.Qty, Cost: tr.Total})
			continue
		}
		need := tr.Qty
		for i := range lots {
			if need == 0 {
				break
			}
			take := min(need, lots[i].Qty)
			if take == 0 {
				continue
			}
			c := lots[i].Cost.Minor * take / lots[i].Qty
			lots[i].Qty -= take
			lots[i].Cost.Minor -= c
			need -= take
		}
	}
	return lots
}

// fundHeldOn is the units of a fund held at the end of a date.
func (a *App) fundHeldOn(asset, date string) int64 {
	var q int64
	for _, l := range a.fundLots(asset, date, nil) {
		q += l.Qty
	}
	return q
}

func exitRateRule(r *ie.Result) string {
	if f, ok := r.Figure("funds.gains.tax"); ok && len(f.Rules) > 0 {
		return f.Rules[0]
	}
	return ""
}

func qtyStr(q int64) string {
	s := fmt.Sprintf("%d.%08d", q/model.QtyScale, q%model.QtyScale)
	s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	return s
}
