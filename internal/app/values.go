package app

import (
	"encoding/json"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/CathalByrneGit/taxfold/internal/ingest"
	"github.com/CathalByrneGit/taxfold/internal/juris/ie"
	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/money"
	"github.com/CathalByrneGit/taxfold/internal/store"
)

// Kinds of value the person can enter.
const (
	ValuePrice = "price"
	ValueReorg = "reorg"
)

// Value is something the person entered that no file holds: a price for
// valuing crypto rewards, or the market values that resolve a merger or
// spin-off. Removed values stay listed (RemovedAt set) as evidence.
type Value struct {
	ID        string       `json:"id"`
	Kind      string       `json:"kind"`
	AddedAt   string       `json:"added_at"`
	RemovedAt string       `json:"removed_at,omitempty"`
	Summary   string       `json:"summary"`
	Price     *model.Price `json:"price,omitempty"`
	Reorg     *model.Reorg `json:"reorg,omitempty"`
	Savings   *Savings     `json:"savings,omitempty"`
	Rates     *Rates       `json:"rates,omitempty"`
	Relief    *Relief      `json:"relief,omitempty"`
}

// Values lists every value entered, oldest first, removed ones included.
func (a *App) Values() []Value {
	out := []Value{}
	for _, in := range a.S.Inputs() {
		v := Value{ID: in.ID, Kind: in.Kind, AddedAt: in.AddedAt, RemovedAt: in.RemovedAt}
		switch in.Kind {
		case ValuePrice:
			var p model.Price
			if json.Unmarshal(in.Body, &p) == nil {
				p.ID = in.ID
				v.Price, v.Summary = &p, priceSummary(p)
			}
		case ValueRates:
			var rt Rates
			if json.Unmarshal(in.Body, &rt) == nil {
				rt.ID = in.ID
				v.Rates, v.Summary = &rt, ratesSummary(rt)
			}
		case ValueSavings:
			var sv Savings
			if json.Unmarshal(in.Body, &sv) == nil {
				sv.ID = in.ID
				v.Savings, v.Summary = &sv, savingsSummary(sv)
			}
		case ValueRelief:
			var rl Relief
			if json.Unmarshal(in.Body, &rl) == nil {
				rl.ID = in.ID
				v.Relief, v.Summary = &rl, reliefSummary(rl)
			}
		case ValueReorg:
			var r model.Reorg
			if json.Unmarshal(in.Body, &r) == nil {
				r.ID = in.ID
				v.Reorg, v.Summary = &r, reorgSummary(r)
			}
		}
		if in.Kind == ValueTradeEdit {
			var e TradeEdit
			if json.Unmarshal(in.Body, &e) == nil {
				v.Summary = tradeEditSummary(e)
			}
		}
		if v.Summary == "" {
			v.Summary = "unreadable value"
		}
		out = append(out, v)
	}
	return out
}

func priceSummary(p model.Price) string {
	s := fmt.Sprintf("%s at €%s each, %s to %s", p.Asset, p.EUR, p.From, p.To)
	if p.Note != "" {
		s += " (" + p.Note + ")"
	}
	return s
}

func reorgSummary(r model.Reorg) string {
	s := fmt.Sprintf("%s on %s: %s new %s shares worth %s", r.From, r.Date, qtyText(r.ToQty), r.To, r.New)
	if r.Retained.Minor > 0 {
		s += fmt.Sprintf("; the %s shares kept worth %s", r.From, r.Retained)
	} else {
		s += fmt.Sprintf("; all %s shares given up", r.From)
	}
	if r.Cash.Minor > 0 {
		s += fmt.Sprintf("; cash %s", r.Cash)
	}
	if r.Note != "" {
		s += " (" + r.Note + ")"
	}
	return s
}

func qtyText(q int64) string {
	s := fmt.Sprintf("%d.%08d", q/model.QtyScale, q%model.QtyScale)
	return strings.TrimSuffix(strings.TrimRight(s, "0"), ".")
}

func (a *App) activePrices() []model.Price {
	var out []model.Price
	for _, v := range a.Values() {
		if v.RemovedAt == "" && v.Price != nil {
			out = append(out, *v.Price)
		}
	}
	return out
}

func (a *App) activeReorgs() []model.Reorg {
	var out []model.Reorg
	for _, v := range a.Values() {
		if v.RemovedAt == "" && v.Reorg != nil {
			out = append(out, *v.Reorg)
		}
	}
	return out
}

func validDate(s string) error {
	if _, err := time.Parse(model.DateLayout, s); err != nil {
		return fmt.Errorf("date %q is not YYYY-MM-DD", s)
	}
	return nil
}

func validAsset(s string) (string, error) {
	s = strings.ToUpper(strings.TrimSpace(s))
	if s == "" || strings.ContainsAny(s, " \t|") {
		return "", fmt.Errorf("asset %q: give the ticker or coin symbol, e.g. DOT", s)
	}
	return s, nil
}

func positiveDecimal(s string) bool {
	r, ok := new(big.Rat).SetString(strings.TrimSpace(s))
	return ok && r.Sign() > 0 && !strings.ContainsAny(s, "eE/")
}

// AddPrice records a price in euro per unit of an asset over a date range
// (inclusive). It values rewards on those dates that came with no value.
// Ranges for the same asset may not overlap, so each reward has one price.
func (a *App) AddPrice(p model.Price) (Value, error) {
	var err error
	if p.Asset, err = validAsset(p.Asset); err != nil {
		return Value{}, err
	}
	if p.To == "" {
		p.To = p.From
	}
	if err := validDate(p.From); err != nil {
		return Value{}, err
	}
	if err := validDate(p.To); err != nil {
		return Value{}, err
	}
	if p.To < p.From {
		return Value{}, fmt.Errorf("the range ends (%s) before it starts (%s)", p.To, p.From)
	}
	p.EUR = strings.TrimPrefix(strings.TrimSpace(p.EUR), "€")
	if !positiveDecimal(p.EUR) {
		return Value{}, fmt.Errorf("price %q: give euro per unit as a number, e.g. 5.53", p.EUR)
	}
	p.Note, p.ID = strings.TrimSpace(p.Note), ""
	for _, q := range a.activePrices() {
		if q.Asset == p.Asset && p.From <= q.To && q.From <= p.To {
			return Value{}, fmt.Errorf("%s already has a price for %s to %s (%s); remove it first", p.Asset, q.From, q.To, q.ID)
		}
	}
	return a.addValue(ValuePrice, p)
}

// AddReorg records the market values that resolve a merger, share exchange
// or spin-off. When it includes cash, the matching unclassified cash payment
// (same day, naming the old shares) is queued as sale proceeds for the person
// to apply; the gain is computed from these values instead.
func (a *App) AddReorg(r model.Reorg) (Value, error) {
	var err error
	if r.From, err = validAsset(r.From); err != nil {
		return Value{}, err
	}
	if r.To, err = validAsset(r.To); err != nil {
		return Value{}, err
	}
	if r.From == r.To {
		return Value{}, fmt.Errorf("the old and new shares must differ (for a split use the trades template)")
	}
	if err := validDate(r.Date); err != nil {
		return Value{}, err
	}
	if r.ToQty <= 0 {
		return Value{}, fmt.Errorf("give the number of new %s shares received", r.To)
	}
	for _, m := range []*money.Amount{&r.Retained, &r.New, &r.Cash} {
		if m.Currency == "" {
			*m = money.New(0, "EUR")
		}
		if m.Currency != "EUR" || m.Minor < 0 {
			return Value{}, fmt.Errorf("market values and cash are in euro and not negative")
		}
	}
	if r.New.Minor == 0 {
		return Value{}, fmt.Errorf("give the market value of the new %s shares on %s", r.To, r.Date)
	}
	r.Note, r.ID = strings.TrimSpace(r.Note), ""
	for _, q := range a.activeReorgs() {
		if q.Date == r.Date && q.From == r.From {
			return Value{}, fmt.Errorf("%s on %s is already resolved (%s); remove it first", r.From, r.Date, q.ID)
		}
	}
	v, err := a.addValue(ValueReorg, r)
	if err != nil || r.Cash.Minor == 0 {
		return v, err
	}
	for _, rec := range a.S.Records() {
		if rec.Date == r.Date && rec.Kind == model.KindUnknown && rec.Amount.Minor > 0 &&
			strings.Contains(strings.ToUpper(rec.Description), r.From) {
			reason := fmt.Sprintf("cash from the %s reorganisation; its gain is computed from the values you entered (%s)", r.From, v.ID)
			if _, err := a.S.SuggestEdit(rec.ID, model.KindProceeds, "value:"+v.ID, reason); err != nil {
				return v, err
			}
		}
	}
	return v, nil
}

func (a *App) addValue(kind string, body any) (Value, error) {
	b, err := json.Marshal(body)
	if err != nil {
		return Value{}, err
	}
	in, err := a.S.AddInput(store.Input{Kind: kind, Body: b})
	if err != nil {
		return Value{}, err
	}
	for _, v := range a.Values() {
		if v.ID == in.ID {
			return v, nil
		}
	}
	return Value{}, fmt.Errorf("value %s was not stored", in.ID)
}

// RemoveValue marks a value removed; it stays listed as evidence.
func (a *App) RemoveValue(id string) error {
	return a.S.RemoveInput(strings.TrimSpace(id))
}

// applyPrices values rewards that have no value with the person's prices.
// It returns the rule line naming the prices used, when any were.
func (a *App) applyPrices(trades []model.Trade) ([]model.Trade, *ie.Value, error) {
	prices := a.activePrices()
	if len(prices) == 0 {
		return trades, nil, nil
	}
	used := map[string]bool{}
	var ids []string
	n := 0
	out := make([]model.Trade, len(trades))
	copy(out, trades)
	for i, t := range out {
		if t.Side != model.Reward || t.Total.Minor != 0 {
			continue
		}
		for _, p := range prices {
			if p.Asset != t.Asset || t.Date < p.From || t.Date > p.To {
				continue
			}
			v, err := money.Times(t.Qty, model.QtyScale, p.EUR, "EUR")
			if err != nil {
				return nil, nil, fmt.Errorf("price %s: %w", p.ID, err)
			}
			out[i].Total = v
			n++
			if !used[p.ID] {
				used[p.ID] = true
				ids = append(ids, p.ID)
			}
			break
		}
	}
	if n == 0 {
		return out, nil, nil
	}
	return out, &ie.Value{ID: "input.prices", Value: int64(n), Unit: "trades",
		Label:  "Rewards valued at the prices you entered (" + strings.Join(ids, ", ") + ")",
		Source: "your entries: `taxfold value list`"}, nil
}

// SetRewardsIncome records the person's decision on whether crypto rewards
// are income: yes, no or unknown.
func (a *App) SetRewardsIncome(value string) error {
	v := model.Tri(strings.ToLower(strings.TrimSpace(value)))
	switch v {
	case model.Yes, model.No:
	case model.TriUnknown, "":
		v = ""
	default:
		return fmt.Errorf("rewards income must be yes, no or unknown, got %q", value)
	}
	set := a.S.Settings()
	set.RewardsIncome = v
	return a.S.UpdateSettings(set)
}

// AddReorgForm parses text fields (as typed in a form or on the command
// line) and adds the reorganisation.
func (a *App) AddReorgForm(date, from, to, qty, newValue, retained, cash, note string) (Value, error) {
	r := model.Reorg{Date: strings.TrimSpace(date), From: from, To: to, Note: note}
	var err error
	if r.ToQty, err = ingest.ParseQty(qty); err != nil || strings.TrimSpace(qty) == "" {
		return Value{}, fmt.Errorf("number of new shares %q is not a number", qty)
	}
	for _, f := range []struct {
		name, s string
		dst     *money.Amount
	}{{"value of the new shares", newValue, &r.New}, {"value of the shares kept", retained, &r.Retained}, {"cash", cash, &r.Cash}} {
		*f.dst = money.New(0, "EUR")
		if strings.TrimSpace(f.s) == "" {
			continue
		}
		if *f.dst, err = ingest.ParseAmount(f.s, "EUR"); err != nil {
			return Value{}, fmt.Errorf("%s: %w", f.name, err)
		}
	}
	return a.AddReorg(r)
}

// SetPAYEIncome records the person's gross pay and pensions for the year
// (e.g. "55000" or "€55,000.00"), used to put USC on investment income in
// the right band. Empty or 0 clears it.
func (a *App) SetPAYEIncome(text string) error {
	var cents int64
	if t := strings.TrimSpace(text); t != "" {
		c, err := parseEuroCents(t)
		if err != nil {
			return err
		}
		cents = c
	}
	set := a.S.Settings()
	set.PAYEIncomeCents = cents
	return a.S.UpdateSettings(set)
}
