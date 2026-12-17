package app

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/CathalByrneGit/taxfold/internal/ingest"
	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/money"
)

// A merger that pays new shares, or cash and new shares, is settled with the
// market value of the new shares on the day (TCA 1997 s584), which no export
// gives. For a Revolut merger that left one old holding for one new one, this
// proposes that value from Yahoo's close for the new shares on the day, at the
// ECB rate. It is an estimate, only proposed, and applied as the same reorg
// value the person could enter by hand, with a note saying where it came from
// (AGENTS.md #2, #6, #7).

// ReorgEstimate is a proposed settlement of one merger.
type ReorgEstimate struct {
	Date     string       `json:"date"`
	From     string       `json:"from"`
	To       string       `json:"to"`
	FromQty  string       `json:"from_qty"` // old shares given up
	ToQty    string       `json:"to_qty"`   // new shares received
	NewValue PastValue    `json:"new_value"`
	Cash     money.Amount `json:"cash"` // cash received, from the statement
	Note     string       `json:"note"`

	toQty int64
}

// ReorgEstimates is what could be proposed and what could not.
type ReorgEstimates struct {
	Estimates []ReorgEstimate `json:"estimates"`
	Skipped   []string        `json:"skipped"`
}

// mergerGroup is the rows Revolut wrote in one second for one merger.
type mergerGroup struct {
	date string
	outs []model.Trade
	ins  []model.Trade
	cash []model.Record
}

// keyField is one part of a Revolut trading source key
// ("revolut-trading|timestamp|type|ticker|quantity|total").
func keyField(key string, i int) string {
	p := strings.Split(key, "|")
	if len(p) > i && p[0] == "revolut-trading" {
		return p[i]
	}
	return ""
}

func second(ts string) string {
	if len(ts) > 19 {
		return ts[:19]
	}
	return ts
}

// unresolvedMergers finds Revolut mergers that gave new shares and have no
// reorganisation entered yet.
func (a *App) unresolvedMergers() []*mergerGroup {
	groups := map[string]*mergerGroup{}
	get := func(ts, date string) *mergerGroup {
		k := second(ts)
		if groups[k] == nil {
			groups[k] = &mergerGroup{date: date}
		}
		return groups[k]
	}
	for _, t := range a.trades() {
		if t.Side == model.Action && strings.HasPrefix(keyField(t.Key, 2), "MERGER - STOCK") {
			g := get(keyField(t.Key, 1), t.Date)
			if t.Qty < 0 {
				g.outs = append(g.outs, t)
			} else {
				g.ins = append(g.ins, t)
			}
		}
	}
	for _, r := range a.S.Records() {
		if strings.HasPrefix(keyField(r.Key, 2), "MERGER - CASH") {
			if g := groups[second(keyField(r.Key, 1))]; g != nil {
				g.cash = append(g.cash, r)
			}
		}
	}
	done := map[string]bool{}
	for _, q := range a.activeReorgs() {
		done[q.Date+"|"+q.From] = true
	}
	var out []*mergerGroup
	for _, g := range groups {
		if len(g.ins) == 0 || len(g.outs) == 0 {
			continue // share-only rows with no counterpart are for the person to look at
		}
		if len(g.outs) == 1 && done[g.date+"|"+g.outs[0].Asset] {
			continue
		}
		out = append(out, g)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].date < out[j].date })
	return out
}

// EstimateReorgs proposes market values for mergers that need them.
func (a *App) EstimateReorgs(ctx context.Context) (*ReorgEstimates, error) {
	res := &ReorgEstimates{Estimates: []ReorgEstimate{}, Skipped: []string{}}
	groups := a.unresolvedMergers()
	if len(groups) == 0 {
		return res, nil
	}
	h, err := a.pastPrices()
	if err != nil {
		return nil, err
	}
	for _, g := range groups {
		if len(g.outs) != 1 || len(g.ins) != 1 {
			res.Skipped = append(res.Skipped, fmt.Sprintf("%s: a merger of several holdings (%d given up, %d received) needs the values entered by hand on the Values page", g.date, len(g.outs), len(g.ins)))
			continue
		}
		out, in := g.outs[0], g.ins[0]
		v, err := h.value(ctx, in.Asset, g.date, in.Qty)
		if err != nil {
			res.Skipped = append(res.Skipped, fmt.Sprintf("%s %s to %s: %v", g.date, out.Asset, in.Asset, err))
			continue
		}
		cash := money.New(0, "EUR")
		for _, r := range g.cash {
			if keyField(r.Key, 3) == out.Asset && r.Amount.Currency == "EUR" && r.Amount.Minor > 0 {
				cash.Minor += r.Amount.Minor
			}
		}
		toQty := qtyStr(in.Qty)
		note := fmt.Sprintf("Estimated, not from a broker notice: %s %s received, at the Yahoo Finance close of %s on %s, %s %s", toQty, in.Asset, v.Symbol, v.PriceDate, v.Price, v.Currency)
		if v.Rate != "" {
			note += fmt.Sprintf(", at the ECB rate of %s %s per euro on %s", v.Rate, v.Currency, v.RateDate)
		}
		note += ". Replace it with the broker's figure if you have it."
		res.Estimates = append(res.Estimates, ReorgEstimate{Date: g.date, From: out.Asset, To: in.Asset,
			FromQty: qtyStr(-out.Qty), ToQty: toQty, NewValue: v, Cash: cash, Note: note, toQty: in.Qty})
	}
	return res, nil
}

// ApplyReorgEstimates records each estimate as a reorganisation. Cash that
// came with it is queued on the Review page as sale proceeds, as for any
// reorganisation.
func (a *App) ApplyReorgEstimates(ctx context.Context) (*ReorgEstimates, error) {
	res, err := a.EstimateReorgs(ctx)
	if err != nil {
		return nil, err
	}
	for _, e := range res.Estimates {
		if _, err := a.AddReorg(model.Reorg{Date: e.Date, From: e.From, To: e.To, ToQty: e.toQty,
			New: e.NewValue.EUR, Cash: e.Cash, Note: e.Note}); err != nil {
			return nil, fmt.Errorf("record the %s to %s merger on %s: %w", e.From, e.To, e.Date, err)
		}
	}
	return res, nil
}

// mergerCashCount is how many of a year's unclassified records are cash paid
// for shares in a merger.
func (a *App) mergerCashCount(year int) int {
	n := 0
	for _, r := range a.RecordsIn(year, model.KindUnknown) {
		if strings.Contains(r.Description, ingest.CashForShares) {
			n++
		}
	}
	return n
}
