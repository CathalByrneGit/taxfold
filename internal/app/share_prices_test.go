package app

import (
	"context"
	"fmt"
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
