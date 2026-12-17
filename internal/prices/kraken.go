// Package prices fetches current crypto prices in euro, for display only.
package prices

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strings"
)

// Source is Kraken's public REST API. It needs no account or key.
const Source = "https://api.kraken.com/0/public"

const maxBody = 8 << 20

// Kraken's names for coins that exports call something else.
var aliases = map[string]string{"XBT": "BTC", "XDG": "DOGE"}

// Fetch returns the last traded price in euro of every coin Kraken lists
// against the euro, keyed by symbol. It asks for all pairs and all tickers,
// so the requests say nothing about which coins the person holds.
func Fetch(ctx context.Context, client *http.Client, base string) (map[string]string, error) {
	var pairs map[string]struct {
		WSName string `json:"wsname"`
	}
	if err := get(ctx, client, base+"/AssetPairs", &pairs); err != nil {
		return nil, err
	}
	var tickers map[string]struct {
		Last []string `json:"c"`
	}
	if err := get(ctx, client, base+"/Ticker", &tickers); err != nil {
		return nil, err
	}
	out := map[string]string{}
	for key, p := range pairs {
		coin, ok := strings.CutSuffix(p.WSName, "/EUR")
		t := tickers[key]
		if !ok || coin == "" || len(t.Last) == 0 {
			continue
		}
		if r, ok := new(big.Rat).SetString(t.Last[0]); !ok || r.Sign() <= 0 {
			continue
		}
		if a := aliases[coin]; a != "" {
			coin = a
		}
		price := t.Last[0]
		if strings.Contains(price, ".") {
			price = strings.TrimRight(strings.TrimRight(price, "0"), ".")
		}
		out[coin] = price
	}
	if len(out) == 0 {
		return nil, errors.New("fetch prices: Kraken returned no euro prices")
	}
	return out, nil
}

func get(ctx context.Context, client *http.Client, url string, into any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "taxfold")
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("fetch prices: could not reach Kraken (are you offline?): %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("fetch prices: Kraken answered %s", resp.Status)
	}
	var body struct {
		Error  []string        `json:"error"`
		Result json.RawMessage `json:"result"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBody)).Decode(&body); err != nil {
		return fmt.Errorf("fetch prices: unreadable answer from Kraken: %w", err)
	}
	if len(body.Error) > 0 {
		return fmt.Errorf("fetch prices: Kraken: %s", strings.Join(body.Error, "; "))
	}
	if err := json.Unmarshal(body.Result, into); err != nil {
		return fmt.Errorf("fetch prices: unreadable answer from Kraken: %w", err)
	}
	return nil
}
