package prices

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strings"
)

// ShareSource is Yahoo Finance's public API. It needs no key, but unlike the
// crypto source it has to be asked about each share by name, so it learns
// which shares are asked about.
const ShareSource = "https://query1.finance.yahoo.com"

// SharePrice is a current price in euro and the listing it came from.
type SharePrice struct {
	EUR    string `json:"eur"`
	Symbol string `json:"symbol"`
}

// FetchShares looks up each query (an ISIN, or a ticker) and returns the last
// price of one unit in euro, converting at the current rate if the listing is
// in another currency. Queries it could not price are absent; the error is
// non-nil only if none could be priced.
func FetchShares(ctx context.Context, client *http.Client, base string, queries []string) (map[string]SharePrice, error) {
	out := map[string]SharePrice{}
	rates := map[string]*big.Rat{}
	var last error
	for _, q := range queries {
		p, err := fetchShare(ctx, client, base, q, rates)
		if err != nil {
			last = err
			continue
		}
		out[q] = p
	}
	if len(out) == 0 && last != nil {
		return nil, last
	}
	return out, nil
}

func fetchShare(ctx context.Context, client *http.Client, base, query string, rates map[string]*big.Rat) (SharePrice, error) {
	var found struct {
		Quotes []struct {
			Symbol string `json:"symbol"`
			Type   string `json:"quoteType"`
		} `json:"quotes"`
	}
	if err := getYahoo(ctx, client, base+"/v1/finance/search?quotesCount=5&newsCount=0&q="+url.QueryEscape(query), &found); err != nil {
		return SharePrice{}, err
	}
	symbol := ""
	for _, x := range found.Quotes {
		if x.Symbol != "" && (x.Type == "EQUITY" || x.Type == "ETF" || x.Type == "MUTUALFUND") {
			symbol = x.Symbol
			break
		}
	}
	if symbol == "" {
		return SharePrice{}, fmt.Errorf("fetch share prices: no listing found for %s", query)
	}
	price, currency, err := quote(ctx, client, base, symbol)
	if err != nil {
		return SharePrice{}, err
	}
	// London quotes many shares in pence.
	switch currency {
	case "GBp", "GBX":
		price.Quo(price, big.NewRat(100, 1))
		currency = "GBP"
	case "ZAc":
		price.Quo(price, big.NewRat(100, 1))
		currency = "ZAR"
	case "ILA":
		price.Quo(price, big.NewRat(100, 1))
		currency = "ILS"
	}
	if currency != "EUR" {
		rate := rates[currency]
		if rate == nil {
			var in string
			if rate, in, err = quote(ctx, client, base, "EUR"+currency+"=X"); err != nil {
				return SharePrice{}, err
			}
			if in != currency {
				return SharePrice{}, fmt.Errorf("fetch share prices: asked for euro to %s, got %s", currency, in)
			}
			rates[currency] = rate
		}
		price.Quo(price, rate)
	}
	s := strings.TrimRight(strings.TrimRight(price.FloatString(4), "0"), ".")
	if s == "" || s == "0" {
		return SharePrice{}, fmt.Errorf("fetch share prices: no usable price for %s", query)
	}
	return SharePrice{EUR: s, Symbol: symbol}, nil
}

func quote(ctx context.Context, client *http.Client, base, symbol string) (*big.Rat, string, error) {
	var body struct {
		Chart struct {
			Result []struct {
				Meta struct {
					Currency string      `json:"currency"`
					Price    json.Number `json:"regularMarketPrice"`
				} `json:"meta"`
			} `json:"result"`
		} `json:"chart"`
	}
	if err := getYahoo(ctx, client, base+"/v8/finance/chart/"+url.PathEscape(symbol)+"?range=1d&interval=1d", &body); err != nil {
		return nil, "", err
	}
	if len(body.Chart.Result) == 0 {
		return nil, "", fmt.Errorf("fetch share prices: no price for %s", symbol)
	}
	m := body.Chart.Result[0].Meta
	r, ok := new(big.Rat).SetString(m.Price.String())
	if !ok || r.Sign() <= 0 || m.Currency == "" {
		return nil, "", fmt.Errorf("fetch share prices: no price for %s", symbol)
	}
	return r, m.Currency, nil
}

func getYahoo(ctx context.Context, client *http.Client, u string, into any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; taxfold)")
	resp, err := client.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // the URL names a holding; keep it out of the message
		}
		return fmt.Errorf("fetch share prices: could not reach Yahoo Finance (are you offline?): %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("fetch share prices: Yahoo Finance answered %s", resp.Status)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBody)).Decode(into); err != nil {
		return fmt.Errorf("fetch share prices: unreadable answer from Yahoo Finance: %w", err)
	}
	return nil
}
