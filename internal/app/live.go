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
)

// Live prices are for display on the Plan and to fill in a what-if. They are
// cached in their own file, apart from the prices the person enters (Values),
// because entered prices value staking rewards and so feed tax figures. No
// report or figure may read them.

const livePricesFile = "live-prices.json"

// LivePrices is whether live prices are on, and the last ones fetched.
type LivePrices struct {
	Enabled bool              `json:"enabled"`
	Fetched string            `json:"fetched,omitempty"` // RFC 3339, empty if never
	Prices  map[string]string `json:"prices"`            // coin -> euro per unit
}

// LivePrices reads the cache. It never goes online.
func (a *App) LivePrices() LivePrices {
	out := LivePrices{}
	if raw, err := os.ReadFile(filepath.Join(a.Dir, livePricesFile)); err == nil {
		if json.Unmarshal(raw, &out) != nil {
			out = LivePrices{} // a damaged cache is the same as none
		}
	}
	out.Enabled = a.S.Settings().LivePrices
	if out.Prices == nil || !out.Enabled {
		out.Prices = map[string]string{}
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
	raw, err := json.Marshal(out)
	if err != nil {
		return a.LivePrices(), err
	}
	tmp, err := os.CreateTemp(a.Dir, livePricesFile+"-*")
	if err != nil {
		return a.LivePrices(), fmt.Errorf("save prices: %w", err)
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(raw)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), filepath.Join(a.Dir, livePricesFile))
	}
	if err != nil {
		return a.LivePrices(), fmt.Errorf("save prices: %w", err)
	}
	return out, nil
}
