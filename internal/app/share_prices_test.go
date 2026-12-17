package app

import (
	"strings"

	"context"
	"fmt"
	"github.com/CathalByrneGit/taxfold/internal/model"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestShareAndManualPrices(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.Now = func() time.Time { return time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC) }
	csv := "date,asset,side,quantity,total_eur,class,isin\n2025-01-10,ACME,buy,10,1000.00,share,US0000000001\n"
	if _, err := a.Import("trades.csv", []byte(csv), ""); err != nil {
		t.Fatal(err)
	}
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path == "/v1/finance/search" {
			if q := r.URL.Query().Get("q"); q != "US0000000001" {
				t.Errorf("looked up %q, want the ISIN", q)
			}
			fmt.Fprint(w, `{"quotes":[{"symbol":"ACME.DE","quoteType":"EQUITY"}]}`)
			return
		}
		fmt.Fprint(w, `{"chart":{"result":[{"meta":{"currency":"EUR","regularMarketPrice":150}}]}}`)
	}))
	defer srv.Close()
	a.SharePriceSource = srv.URL

	if _, err := a.UpdateSharePrices(context.Background()); err == nil || calls != 0 {
		t.Fatalf("went online while off: %d calls, err %v", calls, err)
	}
	if err := a.SetSharePrices(true); err != nil {
		t.Fatal(err)
	}
	if _, err := a.UpdateSharePrices(context.Background()); err != nil {
		t.Fatal(err)
	}
	check := func(price, from string) {
		t.Helper()
		p, err := a.Plan(2026)
		if err != nil {
			t.Fatal(err)
		}
		if h := p.Holdings[0]; h.Price != price || h.PriceID != from {
			t.Fatalf("price %q from %q, want %q from %q", h.Price, h.PriceID, price, from)
		}
	}
	check("150", "Yahoo, ACME.DE")

	// The person's own price wins, and clearing it brings the fetched one back.
	if err := a.SetManualPrice("ACME", "175.50"); err != nil {
		t.Fatal(err)
	}
	check("175.50", "yours")
	for _, bad := range []string{"lots", "-3"} {
		if err := a.SetManualPrice("ACME", bad); err == nil {
			t.Errorf("accepted price %q", bad)
		}
	}
	if err := a.SetManualPrice("ACME", ""); err != nil {
		t.Fatal(err)
	}
	check("150", "Yahoo, ACME.DE")

	// Offline: the error is returned and the last price stays.
	srv.Close()
	if _, err := a.UpdateSharePrices(context.Background()); err == nil {
		t.Fatal("no error while offline")
	}
	check("150", "Yahoo, ACME.DE")
	if err := a.SetSharePrices(false); err != nil {
		t.Fatal(err)
	}
	check("", "")
}

func TestRevolutMetalsEndToEnd(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.Now = func() time.Time { return time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC) }
	if _, err := a.Import("account-statement.csv", []byte(metalsCSVForApp), ""); err != nil {
		t.Fatal(err)
	}
	var searched bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/finance/search" {
			searched = true
		}
		sym := strings.TrimPrefix(r.URL.Path, "/v8/finance/chart/")
		price := map[string]string{"GC=F": "3300", "SI=F": "44", "EURUSD=X": "1.10"}[sym]
		if price == "" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprintf(w, `{"chart":{"result":[{"meta":{"currency":"USD","regularMarketPrice":%s}}]}}`, price)
	}))
	defer srv.Close()
	a.SharePriceSource = srv.URL
	if err := a.SetSharePrices(true); err != nil {
		t.Fatal(err)
	}
	if _, err := a.UpdateSharePrices(context.Background()); err != nil {
		t.Fatal(err)
	}
	p, err := a.Plan(2026)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]PlanHolding{}
	for _, h := range p.Holdings {
		got[h.Asset] = h
	}
	gold, silver := got["XAU"], got["XAG"]
	if gold.Class != model.ClassCommodity || gold.Qty != 40737400 || gold.Price != "3000" || gold.PriceID != "Yahoo, GC=F" {
		t.Fatalf("gold = %+v", gold)
	}
	if silver.Price != "40" || searched {
		t.Fatalf("silver = %+v, searched = %v", silver, searched)
	}
	// Gold's value is its quantity at the price: 0.407374 oz at 3000 euro.
	if gold.Value == nil || gold.Value.Minor != 122212 {
		t.Fatalf("gold value = %+v", gold.Value)
	}
	r, err := a.Report(2026)
	if err != nil {
		t.Fatal(err)
	}
	var flagged int
	for _, f := range r.Flags {
		if strings.Contains(f.ID, "commodity.zero-cost") {
			flagged++
		}
	}
	if flagged != 3 {
		t.Fatalf("%d zero-cost flags, want one per purchase", flagged)
	}
}

const metalsCSVForApp = `Type,Product,Started Date,Completed Date,Description,Amount,Fee,Currency,State,Balance
Exchange,Current,2023-01-03 03:40:33,2023-01-03 03:40:33,Exchanged to XAU,0.288726,0.004331,XAU,COMPLETED,0.284395
Transfer,Current,2023-03-29 17:44:03,2023-03-29 17:44:03,Balance migration to another region or legal entity,-0.284395,0,XAU,COMPLETED,0
Transfer,Current,2023-03-29 17:44:03,2023-03-29 17:44:03,Balance migration to another region or legal entity,0.284395,0,XAU,COMPLETED,0.284395
Exchange,Current,2026-08-27 05:06:35,2026-08-27 05:06:35,Exchanged to XAU,0.124209,0.00123,XAU,COMPLETED,0.407374
Exchange,Current,2026-08-27 05:07:10,2026-08-27 05:07:10,Exchanged to XAG,4.984314,0.053665,XAG,COMPLETED,4.930649
`
