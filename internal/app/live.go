package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/CathalByrneGit/taxfold/internal/prices"
	"github.com/CathalByrneGit/taxfold/internal/store"
)

// Live prices are for display on the Plan and to fill in a what-if. They are
// cached in their own file, apart from the prices the person enters (Values),
// because entered prices value staking rewards and so feed tax figures. No
// report or figure may read them.

// The JSON files are what earlier versions cached prices in; they are only
// read to move them into the database.
const livePricesFile = "live-prices.json"

// LivePrices is whether live prices are on, and the last ones fetched.
type LivePrices struct {
	Enabled bool              `json:"enabled"`
	Fetched string            `json:"fetched,omitempty"` // RFC 3339, empty if never
	Prices  map[string]string `json:"prices"`            // coin -> euro per unit
}

// LivePrices reads the last fetch. It never goes online.
func (a *App) LivePrices() LivePrices {
	out := LivePrices{Prices: map[string]string{}, Enabled: a.S.Settings().LivePrices}
	a.importOldPrices()
	snap, ok := a.S.LatestPrices(store.SourceKraken)
	if !ok || !out.Enabled {
		return out
	}
	out.Fetched = snap.Fetched
	for coin, q := range snap.Prices {
		out.Prices[coin] = q.EUR
	}
	return out
}

// SetLivePrices turns fetching and showing live prices on or off.
func (a *App) SetLivePrices(on bool) error {
	set := a.S.Settings()
	set.LivePrices = on
	return a.S.UpdateSettings(set)
}

// UpdateLivePrices fetches current prices and caches them. On any failure
// the previous cache is left as it was and returned with the error.
func (a *App) UpdateLivePrices(ctx context.Context) (LivePrices, error) {
	if !a.S.Settings().LivePrices {
		return a.LivePrices(), errors.New("live crypto prices are off: turn them on in Settings or with `taxfold prices on`")
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	client, base := a.HTTP, a.PriceSource
	if client == nil {
		client = http.DefaultClient
	}
	if base == "" {
		base = prices.Source
	}
	got, err := prices.Fetch(ctx, client, base)
	if err != nil {
		return a.LivePrices(), err
	}
	out := LivePrices{Enabled: true, Fetched: a.now().UTC().Format(time.RFC3339), Prices: got}
	snap := store.PriceSnapshot{Source: store.SourceKraken, Fetched: out.Fetched, Prices: map[string]store.PriceQuote{}}
	for coin, eur := range got {
		snap.Prices[coin] = store.PriceQuote{EUR: eur}
	}
	if err := a.S.SavePrices(snap); err != nil {
		return a.LivePrices(), fmt.Errorf("save prices: %w", err)
	}
	return out, nil
}

// importOldPrices moves prices cached in JSON files, as earlier versions
// kept them, into the database, once. A file that cannot be read is left alone.
func (a *App) importOldPrices() {
	if _, ok := a.S.LatestPrices(store.SourceKraken); !ok {
		var old LivePrices
		if readJSON(filepath.Join(a.Dir, livePricesFile), &old) && old.Fetched != "" {
			snap := store.PriceSnapshot{Source: store.SourceKraken, Fetched: old.Fetched, Prices: map[string]store.PriceQuote{}}
			for coin, eur := range old.Prices {
				snap.Prices[coin] = store.PriceQuote{EUR: eur}
			}
			if a.S.SavePrices(snap) == nil {
				os.Remove(filepath.Join(a.Dir, livePricesFile))
			}
		}
	}
	if _, ok := a.S.LatestPrices(store.SourceYahoo); !ok {
		var old SharePrices
		if readJSON(filepath.Join(a.Dir, sharePricesFile), &old) && old.Fetched != "" {
			snap := store.PriceSnapshot{Source: store.SourceYahoo, Fetched: old.Fetched, Prices: map[string]store.PriceQuote{}, Missed: old.Missed}
			for asset, p := range old.Prices {
				snap.Prices[asset] = store.PriceQuote{EUR: p.EUR, Symbol: p.Symbol}
			}
			if a.S.SavePrices(snap) == nil {
				os.Remove(filepath.Join(a.Dir, sharePricesFile))
			}
		}
	}
}

func readJSON(path string, into any) bool {
	raw, err := os.ReadFile(path)
	return err == nil && json.Unmarshal(raw, into) == nil
}
