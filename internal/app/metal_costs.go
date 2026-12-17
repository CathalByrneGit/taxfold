package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/CathalByrneGit/taxfold/internal/fx"
	"github.com/CathalByrneGit/taxfold/internal/ingest"
	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/money"
	"github.com/CathalByrneGit/taxfold/internal/prices"
)

// A Revolut metals export has no euro amounts (internal/ingest/revolut_metals.go),
// so a purchase has a cost of nothing until the person gives one. This works
// out an estimate from Yahoo's daily close for the metal on the purchase date
// and the ECB rate for that day. It is an estimate, not what was paid: the
// day's close is not the price at the minute of purchase, and Revolut adds a
// spread. It is only proposed. Applying it is a trade edit like any other,
// with a note saying where it came from, and removing the edit puts the trade
// back as imported (AGENTS.md #2, #6, #7).

// CostEstimate is a proposed cost for one metals purchase and how it was worked out.
type CostEstimate struct {
	TradeID   string       `json:"trade_id"`
	Asset     string       `json:"asset"`
	Date      string       `json:"date"`
	Ounces    string       `json:"ounces"`     // bought, the fee included
	Symbol    string       `json:"symbol"`     // the Yahoo futures contract
	PriceDate string       `json:"price_date"` // the trading day the close is from
	USDPerOz  string       `json:"usd_per_oz"` // the close
	RateDate  string       `json:"rate_date"`  // the day the ECB rate is from
	Rate      string       `json:"rate"`       // USD per euro
	Total     money.Amount `json:"total"`      // the proposed cost
	Note      string       `json:"note"`
}

// grossQty is what a metals purchase credited before Revolut's fee, which the
// fee was taken from: the amount the person bought. It reads the source key
// the import wrote; any other trade is just its quantity.
func grossQty(t model.Trade) int64 {
	if p := strings.Split(t.Key, "|"); len(p) >= 7 && p[0] == "revolut-metals" {
		if q, err := ingest.ParseQty(strings.TrimPrefix(p[4], "-")); err == nil && q > 0 {
			return q
		}
	}
	return t.Qty
}

// history is what an estimate needs to price something on a past day: Yahoo
// for the close and the ECB rates already fetched to turn it into euro.
type history struct {
	a      *App
	client *http.Client
	base   string
	tab    *fx.Table
	seen   map[[2]string]pastClose
}

type pastClose struct{ price, cur, on string }

// pastPrices checks an estimate may go ahead: it asks Yahoo Finance for past
// prices, which needs share prices switched on (AGENTS.md #8), and uses the
// ECB rates, which must have been fetched (`taxfold fx update`).
func (a *App) pastPrices() (*history, error) {
	if !a.S.Settings().LiveSharePrices {
		return nil, errors.New("estimating asks Yahoo Finance for past prices: turn on share prices in Settings (or `taxfold prices shares on`) first")
	}
	tab, err := a.fxTable()
	if err != nil {
		return nil, err
	}
	if tab == nil {
		return nil, errors.New("estimating converts at the ECB rate for each day: run `taxfold fx update` first")
	}
	h := &history{a: a, client: a.HTTP, base: a.SharePriceSource, tab: tab, seen: map[[2]string]pastClose{}}
	if h.client == nil {
		h.client = http.DefaultClient
	}
	if h.base == "" {
		h.base = prices.ShareSource
	}
	return h, nil
}

// PastValue is a quantity valued at a past day's close.
type PastValue struct {
	Symbol    string       `json:"symbol"`
	PriceDate string       `json:"price_date"` // the trading day the close is from
	Price     string       `json:"price"`      // the close, in Currency
	Currency  string       `json:"currency"`
	RateDate  string       `json:"rate_date,omitempty"` // the day the ECB rate is from; empty for euro
	Rate      string       `json:"rate,omitempty"`      // Currency per euro
	EUR       money.Amount `json:"eur"`
}

// value prices qty (scaled by QtyScale) of symbol at the close on date, in euro.
func (h *history) value(ctx context.Context, symbol, date string, qty int64) (PastValue, error) {
	c, ok := h.seen[[2]string{symbol, date}]
	if !ok {
		p, cur, on, err := prices.CloseOn(ctx, h.client, h.base, symbol, date)
		if err != nil {
			return PastValue{}, err
		}
		c = pastClose{p, cur, on}
		h.seen[[2]string{symbol, date}] = c
	}
	v := PastValue{Symbol: symbol, PriceDate: c.on, Price: c.price, Currency: c.cur}
	native, err := money.Times(qty, model.QtyScale, c.price, c.cur)
	if err != nil {
		return PastValue{}, err
	}
	if c.cur == "EUR" {
		v.EUR = native
		return v, nil
	}
	rate, rateOn, err := h.tab.Rate(c.cur, date)
	if err != nil {
		return PastValue{}, fmt.Errorf("%s is quoted in %s: %w", symbol, c.cur, err)
	}
	if v.EUR, err = native.ConvertPer(rate, "EUR"); err != nil {
		return PastValue{}, err
	}
	v.Rate, v.RateDate = rate, rateOn
	return v, nil
}

// EstimateMetalCosts proposes a cost for every metals purchase that has none.
func (a *App) EstimateMetalCosts(ctx context.Context) ([]CostEstimate, error) {
	var todo []model.Trade
	for _, t := range a.trades() {
		if t.Class == model.ClassCommodity && t.Side == model.Buy && t.Total.Minor == 0 {
			todo = append(todo, t)
		}
	}
	out := []CostEstimate{}
	if len(todo) == 0 {
		return out, nil
	}
	h, err := a.pastPrices()
	if err != nil {
		return nil, err
	}
	for _, t := range todo {
		sym, ok := prices.MetalSymbol(t.Asset)
		if !ok {
			continue
		}
		gross := grossQty(t)
		v, err := h.value(ctx, sym, t.Date, gross)
		if err != nil {
			return nil, fmt.Errorf("%s on %s: %w", t.Asset, t.Date, err)
		}
		if v.Currency != "USD" {
			return nil, fmt.Errorf("%s: Yahoo quoted %s in %s, not US dollars: not estimated", t.Asset, sym, v.Currency)
		}
		oz := qtyStr(gross)
		out = append(out, CostEstimate{TradeID: t.ID, Asset: t.Asset, Date: t.Date, Ounces: oz, Symbol: sym,
			PriceDate: v.PriceDate, USDPerOz: v.Price, RateDate: v.RateDate, Rate: v.Rate, Total: v.EUR,
			Note: fmt.Sprintf("Estimated, not what you paid: %s oz at the Yahoo Finance close of %s (gold, silver, platinum or palladium futures) on %s, $%s per oz, at the ECB rate of %s USD per euro on %s. Replace it with the real amount if you know it.",
				oz, sym, v.PriceDate, v.Price, v.Rate, v.RateDate)})
	}
	return out, nil
}

// ApplyMetalCosts works out the estimates and records each as an edit to its
// trade, and returns them. A trade that already has a cost is not touched.
func (a *App) ApplyMetalCosts(ctx context.Context) ([]CostEstimate, error) {
	est, err := a.EstimateMetalCosts(ctx)
	if err != nil {
		return nil, err
	}
	for _, e := range est {
		if _, err := a.EditTrade(TradeEditForm{TradeID: e.TradeID, Total: e.Total.Decimal(), Note: e.Note}); err != nil {
			return nil, fmt.Errorf("record the estimate for %s on %s: %w", e.Asset, e.Date, err)
		}
	}
	return est, nil
}
