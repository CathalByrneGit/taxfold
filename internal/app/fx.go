package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/CathalByrneGit/taxfold/internal/fx"
	"github.com/CathalByrneGit/taxfold/internal/juris/ie"
	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/money"
	"github.com/CathalByrneGit/taxfold/internal/store"
)

// FXStatus describes the exchange-rate file in use, if any.
type FXStatus struct {
	Loaded  bool   `json:"loaded"`
	SHA256  string `json:"sha256,omitempty"`
	Source  string `json:"source,omitempty"`
	Fetched string `json:"fetched,omitempty"`
	First   string `json:"first,omitempty"`
	Last    string `json:"last,omitempty"`
	// NonEUR counts trades whose totals are not in euro and need a rate.
	NonEUR int `json:"non_eur_trades"`
	// Missing counts those trades with no rate in the file.
	Missing int `json:"missing_rates"`
	// NonEURPayments and MissingPayments count cash records the same way.
	NonEURPayments  int      `json:"non_eur_payments"`
	MissingPayments int      `json:"missing_payment_rates"`
	Currencies      []string `json:"currencies"` // in the rates file
	URL             string   `json:"url"`        // what `fx update` fetches
}

var fxCache struct {
	sync.Mutex
	sha string
	tab *fx.Table
}

func (a *App) fxSource() string {
	if a.FXSource != "" {
		return a.FXSource
	}
	return fx.Source
}

// FXStatus reports the rate file in use and how many trades need it.
func (a *App) FXStatus() FXStatus {
	set := a.S.Settings().FX
	st := FXStatus{Loaded: set.SHA256 != "", SHA256: set.SHA256, Source: set.Source, Fetched: set.Fetched, First: set.First, Last: set.Last, URL: a.fxSource()}
	tab, _ := a.fxTable()
	for _, t := range a.S.Trades() {
		if t.Total.Currency == "EUR" {
			continue
		}
		st.NonEUR++
		if _, _, err := tab.Rate(t.Total.Currency, t.Date); err != nil {
			st.Missing++
		}
	}
	for _, r := range a.S.Records() {
		if r.Amount.Currency == "EUR" || r.Amount.Currency == "" {
			continue
		}
		st.NonEURPayments++
		if _, _, err := tab.Rate(r.Amount.Currency, r.Date); err != nil {
			st.MissingPayments++
		}
	}
	st.Currencies = []string{}
	if tab != nil {
		st.Currencies = tab.Currencies()
	}
	return st
}

// UpdateFX downloads the ECB reference-rate file. It is the only place
// taxfold fetches rates, and runs only when the person asks (AGENTS.md #8).
func (a *App) UpdateFX(ctx context.Context) (FXStatus, error) {
	client := a.HTTP
	if client == nil {
		client = &http.Client{Timeout: 60 * time.Second}
	}
	raw, err := fx.Fetch(ctx, client, a.fxSource())
	if err != nil {
		return a.FXStatus(), err
	}
	return a.ImportFX(a.fxSource(), raw)
}

// ImportFX uses a rate file the person downloaded themselves.
func (a *App) ImportFX(name string, raw []byte) (FXStatus, error) {
	tab, err := fx.Parse(raw)
	if err != nil {
		return a.FXStatus(), fmt.Errorf("%s: %w", filepath.Base(name), err)
	}
	if err := store.WriteBlob(a.Dir, tab.SHA256, raw); err != nil {
		return a.FXStatus(), err
	}
	set := a.S.Settings()
	set.FX = model.FXSettings{SHA256: tab.SHA256, Source: name, Fetched: a.now().UTC().Format(time.RFC3339), First: tab.First, Last: tab.Last}
	if name != a.fxSource() {
		set.FX.Source = filepath.Base(name)
	}
	if err := a.S.UpdateSettings(set); err != nil {
		return a.FXStatus(), err
	}
	return a.FXStatus(), nil
}

// fxTable loads the rate file named in settings, checking its hash. With
// no file it returns nil (every lookup then fails).
func (a *App) fxTable() (*fx.Table, error) {
	sha := a.S.Settings().FX.SHA256
	if sha == "" {
		return nil, nil
	}
	fxCache.Lock()
	defer fxCache.Unlock()
	if fxCache.sha == sha {
		return fxCache.tab, nil
	}
	raw, err := os.ReadFile(filepath.Join(store.BlobDir(a.Dir), sha))
	if err != nil {
		return nil, fmt.Errorf("exchange rates: %w", err)
	}
	if sum := sha256.Sum256(raw); hex.EncodeToString(sum[:]) != sha {
		return nil, fmt.Errorf("exchange rates: the stored file does not match its hash %s", sha)
	}
	tab, err := fx.Parse(raw)
	if err != nil {
		return nil, err
	}
	fxCache.sha, fxCache.tab = sha, tab
	return tab, nil
}

// toEUR converts trades not in euro at the ECB rate for their date. Trades
// with no rate are left out and flagged. It returns the rule line that
// records the rate file used, when any trade was converted.
func (a *App) toEUR(trades []model.Trade) ([]model.Trade, []ie.Flag, *ie.Value, error) {
	tab, err := a.fxTable()
	if err != nil {
		return nil, nil, nil, err
	}
	out := make([]model.Trade, 0, len(trades))
	var flags []ie.Flag
	converted := 0
	for _, t := range trades {
		if t.Total.Currency == "EUR" {
			out = append(out, t)
			continue
		}
		rate, _, err := tab.Rate(t.Total.Currency, t.Date)
		if err == nil {
			var eur money.Amount
			if eur, err = t.Total.ConvertPer(rate, "EUR"); err == nil {
				t.Total = eur
				out = append(out, t)
				converted++
				continue
			}
		}
		hint := "Run `taxfold fx update` (or Update rates on the Settings page) to fetch the ECB's reference rates."
		if tab != nil {
			hint = err.Error() + "."
		}
		flags = append(flags, ie.Flag{ID: "fx.missing." + t.ID,
			Message: fmt.Sprintf("The %s of %s on %s is in %s and taxfold has no exchange rate for it, so it is left out of the CGT figures. %s", t.Side, t.Asset, t.Date, t.Total, hint),
			Refs:    []string{t.ID}})
	}
	if converted == 0 {
		return out, flags, nil, nil
	}
	set := a.S.Settings().FX
	v := &ie.Value{ID: "fx.ecb", Value: int64(converted), Unit: "trades",
		Label:  fmt.Sprintf("Trades not in euro converted at the ECB reference rate for the day, or the last day before it with one (rates file %s, %s to %s)", set.SHA256[:12], set.First, set.Last),
		Source: fx.Page}
	return out, flags, v, nil
}

// recordsToEUR converts payments not in euro (and any tax withheld on them)
// at the ECB rate for their date. Payments with no rate are left as they
// are; the computation flags them. It returns the rule line for the rate
// file when any payment was converted.
func (a *App) recordsToEUR(recs []model.Record) ([]model.Record, *ie.Value, error) {
	tab, err := a.fxTable()
	if err != nil || tab == nil {
		return recs, nil, err
	}
	out := make([]model.Record, len(recs))
	copy(out, recs)
	n := 0
	for i, r := range out {
		if r.Amount.Currency == "EUR" || r.Amount.Currency == "" {
			continue
		}
		rate, _, err := tab.Rate(r.Amount.Currency, r.Date)
		if err != nil {
			continue
		}
		amt, err := r.Amount.ConvertPer(rate, "EUR")
		if err != nil {
			continue
		}
		wh := money.New(0, "EUR")
		if r.Withheld.Minor != 0 {
			if wh, err = r.Withheld.ConvertPer(rate, "EUR"); err != nil {
				continue
			}
		}
		out[i].Description = fmt.Sprintf("%s · %s at %s %s/EUR (ECB)", r.Description, r.Amount, rate, r.Amount.Currency)
		out[i].Amount, out[i].Withheld = amt, wh
		n++
	}
	if n == 0 {
		return out, nil, nil
	}
	set := a.S.Settings().FX
	return out, &ie.Value{ID: "fx.ecb.payments", Value: int64(n), Unit: "payments",
		Label:  fmt.Sprintf("Payments not in euro converted at the ECB reference rate for the day, or the last day before it with one (rates file %s, %s to %s)", set.SHA256[:12], set.First, set.Last),
		Source: fx.Page}, nil
}
