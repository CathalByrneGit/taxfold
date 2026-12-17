package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/money"
	"github.com/CathalByrneGit/taxfold/internal/prices"
	"github.com/CathalByrneGit/taxfold/internal/store"
)

// Share prices work like live crypto prices (live.go): off until turned on,
// fetched only when asked, cached apart, and never read by any tax figure.

const sharePricesFile = "share-prices.json"

// SharePrices is whether share prices are on, and the last ones fetched.
type SharePrices struct {
	Enabled bool                         `json:"enabled"`
	Fetched string                       `json:"fetched,omitempty"` // RFC 3339, empty if never
	Prices  map[string]prices.SharePrice `json:"prices"`            // asset -> price
	// Missed lists held shares the last refresh found no price for.
	Missed []string `json:"missed"`
}

// SharePrices reads the last fetch. It never goes online.
func (a *App) SharePrices() SharePrices {
	out := SharePrices{Prices: map[string]prices.SharePrice{}, Missed: []string{}, Enabled: a.S.Settings().LiveSharePrices}
	a.importOldPrices()
	snap, ok := a.S.LatestPrices(store.SourceYahoo)
	if !ok || !out.Enabled {
		return out
	}
	out.Fetched = snap.Fetched
	for asset, q := range snap.Prices {
		out.Prices[asset] = prices.SharePrice{EUR: q.EUR, Symbol: q.Symbol}
	}
	out.Missed = snap.Missed
	return out
}

// SetSharePrices turns fetching and showing share prices on or off.
func (a *App) SetSharePrices(on bool) error {
	set := a.S.Settings()
	set.LiveSharePrices = on
	return a.S.UpdateSettings(set)
}

// UpdateSharePrices fetches prices for the shares held now and caches them.
// On failure the previous cache is left as it was and returned with the error.
func (a *App) UpdateSharePrices(ctx context.Context) (SharePrices, error) {
	if !a.S.Settings().LiveSharePrices {
		return a.SharePrices(), errors.New("share prices are off: turn them on in Settings or with `taxfold prices shares on`")
	}
	p, err := a.Plan(a.now().Year())
	if err != nil {
		return a.SharePrices(), err
	}
	isins := map[string]string{}
	for _, t := range a.trades() {
		if t.ISIN != "" {
			isins[t.Asset] = t.ISIN
		}
	}
	query := map[string]string{} // asset -> what to look up
	var queries []string
	for _, h := range p.Holdings {
		if h.Class == model.ClassCrypto {
			continue
		}
		q := h.Asset
		if isins[h.Asset] != "" {
			q = isins[h.Asset]
		}
		if sym, ok := prices.MetalSymbol(h.Asset); ok && h.Class == model.ClassCommodity {
			q = sym
		}
		query[h.Asset] = q
		queries = append(queries, q)
	}
	out := SharePrices{Enabled: true, Fetched: a.now().UTC().Format(time.RFC3339), Prices: map[string]prices.SharePrice{}, Missed: []string{}}
	if len(queries) > 0 {
		ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		client, base := a.HTTP, a.SharePriceSource
		if client == nil {
			client = http.DefaultClient
		}
		if base == "" {
			base = prices.ShareSource
		}
		got, err := prices.FetchShares(ctx, client, base, queries)
		if err != nil {
			return a.SharePrices(), err
		}
		for asset, q := range query {
			if sp, ok := got[q]; ok {
				out.Prices[asset] = sp
			} else {
				out.Missed = append(out.Missed, asset)
			}
		}
		sort.Strings(out.Missed)
	}
	snap := store.PriceSnapshot{Source: store.SourceYahoo, Fetched: out.Fetched, Prices: map[string]store.PriceQuote{}, Missed: out.Missed}
	for asset, p := range out.Prices {
		snap.Prices[asset] = store.PriceQuote{EUR: p.EUR, Symbol: p.Symbol}
	}
	if err := a.S.SavePrices(snap); err != nil {
		return a.SharePrices(), fmt.Errorf("save prices: %w", err)
	}
	return out, nil
}

// SetManualPrice sets the person's own current price for a holding, in euro
// per unit; empty removes it. It comes before any fetched price and, like
// them, changes no tax figures.
func (a *App) SetManualPrice(asset, eur string) error {
	if asset = strings.TrimSpace(asset); asset == "" {
		return errors.New("price: which holding?")
	}
	set := a.S.Settings()
	next := map[string]string{}
	for k, v := range set.ManualPrices {
		next[k] = v
	}
	eur = strings.TrimPrefix(strings.TrimSpace(eur), "€")
	if eur == "" {
		delete(next, asset)
	} else {
		if _, err := money.Times(model.QtyScale, model.QtyScale, eur, "EUR"); err != nil || strings.HasPrefix(eur, "-") {
			return fmt.Errorf("price %q: give euro per unit, such as 12.34", eur)
		}
		next[asset] = eur
	}
	set.ManualPrices = next
	return a.S.UpdateSettings(set)
}
