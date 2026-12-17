package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/CathalByrneGit/taxfold/internal/ingest"
	"github.com/CathalByrneGit/taxfold/internal/juris/ie"
	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/money"
)

// ValueTradeEdit is a correction to one imported trade. The imported trade is
// never changed: the edit is a value laid over it, and removing the value
// puts the trade back as imported.
const ValueTradeEdit = "trade-edit"

// sideExcluded leaves a trade out of every calculation.
const sideExcluded = "exclude"

// TradeEdit is what a person says an imported trade should be.
type TradeEdit struct {
	ID      string           `json:"id,omitempty"` // the value it is stored as
	TradeID string           `json:"trade_id"`
	Side    string           `json:"side"` // buy, sell, reward, action or exclude
	Qty     int64            `json:"qty"`
	Total   money.Amount     `json:"total"`
	Class   model.AssetClass `json:"class,omitempty"`
	Note    string           `json:"note,omitempty"`
}

// TradeEditForm is a TradeEdit as typed. Empty Qty, Total or Class keep what
// was imported.
type TradeEditForm struct {
	TradeID string `json:"trade_id"`
	Side    string `json:"side"`
	Qty     string `json:"qty"`
	Total   string `json:"total"` // euro
	Class   string `json:"class"`
	Note    string `json:"note"`
}

func tradeEditSummary(e TradeEdit) string {
	s := fmt.Sprintf("trade %s is left out", e.TradeID)
	if e.Side != sideExcluded {
		s = fmt.Sprintf("trade %s is a %s of %s for %s", e.TradeID, e.Side, qtyStr(abs64(e.Qty)), e.Total)
		if e.Class != "" {
			s += " (" + string(e.Class) + ")"
		}
	}
	if e.Note != "" {
		s += ": " + e.Note
	}
	return s
}

func abs64(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}

// tradeEdits are the active edits by trade ID; a later edit replaces an earlier one.
func (a *App) tradeEdits() map[string]TradeEdit {
	out := map[string]TradeEdit{}
	for _, in := range a.S.Inputs() {
		if in.Kind != ValueTradeEdit || in.RemovedAt != "" {
			continue
		}
		var e TradeEdit
		if json.Unmarshal(in.Body, &e) == nil {
			e.ID = in.ID
			out[e.TradeID] = e
		}
	}
	return out
}

func (e TradeEdit) apply(t model.Trade) model.Trade {
	t.Side, t.Qty, t.Total = model.Side(e.Side), e.Qty, e.Total
	if e.Class != "" {
		t.Class = e.Class
	}
	return t
}

// trades are the imported trades with the person's edits applied. Everything
// that computes or counts trades reads these.
func (a *App) trades() []model.Trade {
	edits := a.tradeEdits()
	out := []model.Trade{}
	for _, t := range a.S.Trades() {
		e, ok := edits[t.ID]
		switch {
		case !ok:
			out = append(out, t)
		case e.Side != sideExcluded:
			out = append(out, e.apply(t))
		}
	}
	return out
}

// editRule names the edits in use, for the report.
func (a *App) editRule() *ie.Value {
	edits := a.tradeEdits()
	if len(edits) == 0 {
		return nil
	}
	var ids []string
	for _, v := range a.Values() {
		if v.Kind == ValueTradeEdit && v.RemovedAt == "" {
			ids = append(ids, v.ID)
		}
	}
	return &ie.Value{ID: "input.trade-edits", Value: int64(len(edits)), Unit: "trades",
		Label:  "Imported trades you corrected (" + strings.Join(ids, ", ") + ")",
		Source: "your entries: `taxfold value list`"}
}

// EditTrade records a correction to one imported trade, replacing any earlier
// correction to it.
func (a *App) EditTrade(f TradeEditForm) (Value, error) {
	var cur model.Trade
	found := false
	for _, t := range a.S.Trades() {
		if t.ID == f.TradeID {
			cur, found = t, true
		}
	}
	if !found {
		return Value{}, fmt.Errorf("no trade %q", f.TradeID)
	}
	prev, hadEdit := a.tradeEdits()[f.TradeID]
	if hadEdit && prev.Side != sideExcluded {
		cur = prev.apply(cur)
	}
	e := TradeEdit{TradeID: f.TradeID, Side: strings.TrimSpace(f.Side), Qty: cur.Qty, Total: cur.Total, Class: cur.Class, Note: strings.TrimSpace(f.Note)}
	if e.Side == "" {
		e.Side = string(cur.Side)
	}
	switch model.Side(e.Side) {
	case model.Buy, model.Sell, model.Reward, model.Action, sideExcluded:
	default:
		return Value{}, errors.New("choose buy, sell, reward, action or exclude")
	}
	if q := strings.TrimSpace(f.Qty); q != "" {
		n, err := ingest.ParseQty(q)
		if err != nil || n == 0 {
			return Value{}, fmt.Errorf("quantity %q: give a number such as 66.9", q)
		}
		e.Qty = n
	}
	switch model.Side(e.Side) {
	case model.Buy, model.Sell, model.Reward:
		e.Qty = abs64(e.Qty)
		if e.Qty == 0 {
			return Value{}, errors.New("give the quantity")
		}
	}
	if t := strings.TrimSpace(f.Total); t != "" {
		amt, err := ingest.ParseAmount(t, "EUR")
		if err != nil || amt.Minor < 0 {
			return Value{}, fmt.Errorf("total %q: give an amount in euro such as 61.20", t)
		}
		e.Total = money.New(amt.Minor, "EUR")
	}
	if (e.Side == string(model.Sell) || e.Side == string(model.Buy)) && e.Side != string(cur.Side) && strings.TrimSpace(f.Total) == "" {
		return Value{}, fmt.Errorf("give the total in euro for the %s", e.Side)
	}
	switch c := model.AssetClass(strings.TrimSpace(f.Class)); c {
	case "":
	case model.ClassShare, model.ClassFund, model.ClassCrypto, model.ClassCommodity:
		e.Class = c
	default:
		return Value{}, errors.New("type must be share, fund, crypto or commodity")
	}
	v, err := a.addValue(ValueTradeEdit, e)
	if err != nil {
		return Value{}, err
	}
	if hadEdit {
		if err := a.RemoveValue(prev.ID); err != nil {
			return v, err
		}
	}
	return v, nil
}
