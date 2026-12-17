package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/money"
	"github.com/CathalByrneGit/taxfold/internal/prices"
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

// SharePrices reads the cache. It never goes online.
func (a *App) SharePrices() SharePrices {
	out := SharePrices{}
	if raw, err := os.ReadFile(filepath.Join(a.Dir, sharePricesFile)); err == nil {
		if json.Unmarshal(raw, &out) != nil {
			out = SharePrices{}
		}
	}
	out.Enabled = a.S.Settings().LiveSharePrices
	if out.Prices == nil || !out.Enabled {
		out.Prices = map[string]prices.SharePrice{}
	}
	if out.Missed == nil {
		out.Missed = []string{}
	}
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
	raw, err := json.Marshal(out)
	if err != nil {
		return a.SharePrices(), err
	}
	tmp, err := os.CreateTemp(a.Dir, sharePricesFile+"-*")
	if err != nil {
		return a.SharePrices(), fmt.Errorf("save prices: %w", err)
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(raw)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), filepath.Join(a.Dir, sharePricesFile))
	}
	if err != nil {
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
