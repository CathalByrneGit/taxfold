package prices

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFetchShares(t *testing.T) {
	symbols := map[string]string{"EURO": "EU.DE", "DOLLAR": "US", "PENCE": "UK.L", "BROKEN": "BAD"}
	quotes := map[string][2]string{ // symbol -> currency, price
		"EU.DE": {"EUR", "124.045"}, "US": {"USD", "220"}, "UK.L": {"GBp", "3400"},
		"EURUSD=X": {"USD", "1.10"}, "EURGBP=X": {"GBP", "0.85"},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/finance/search" {
			if s := symbols[r.URL.Query().Get("q")]; s != "" {
				fmt.Fprintf(w, `{"quotes":[{"symbol":%q,"quoteType":"EQUITY"}]}`, s)
			} else {
				fmt.Fprint(w, `{"quotes":[]}`)
			}
			return
		}
		q, ok := quotes[strings.TrimPrefix(r.URL.Path, "/v8/finance/chart/")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		fmt.Fprintf(w, `{"chart":{"result":[{"meta":{"currency":%q,"regularMarketPrice":%s}}]}}`, q[0], q[1])
	}))
	defer srv.Close()

	got, err := FetchShares(context.Background(), srv.Client(), srv.URL, []string{"EURO", "DOLLAR", "PENCE", "BROKEN", "UNKNOWN"})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"EURO":   "124.045",
		"DOLLAR": "200", // 220 USD at 1.10
		"PENCE":  "40",  // 3400p is £34, at 0.85
	}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for k, v := range want {
		if got[k].EUR != v {
			t.Errorf("%s: got %q, want %q", k, got[k].EUR, v)
		}
	}
	if _, err := FetchShares(context.Background(), srv.Client(), srv.URL, []string{"UNKNOWN"}); err == nil {
		t.Error("no error when nothing could be priced")
	}
	srv.Close()
	_, err = FetchShares(context.Background(), srv.Client(), srv.URL, []string{"SECRETISIN"})
	if err == nil || !strings.Contains(err.Error(), "offline") || strings.Contains(err.Error(), "SECRETISIN") {
		t.Errorf("offline error = %v", err)
	}
}

func TestMetalPricedFromFutures(t *testing.T) {
	sym, ok := MetalSymbol("xau")
	if !ok || sym != "GC=F" {
		t.Fatalf("MetalSymbol(xau) = %q, %v", sym, ok)
	}
	if _, ok := MetalSymbol("BTC"); ok {
		t.Fatal("a coin has no metal symbol")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/finance/search" {
			t.Errorf("a futures symbol is quoted directly, not searched for")
		}
		quotes := map[string][2]string{"GC=F": {"USD", "3300"}, "EURUSD=X": {"USD", "1.10"}}
		q, ok := quotes[strings.TrimPrefix(r.URL.Path, "/v8/finance/chart/")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		fmt.Fprintf(w, `{"chart":{"result":[{"meta":{"currency":%q,"regularMarketPrice":%s}}]}}`, q[0], q[1])
	}))
	defer srv.Close()
	got, err := FetchShares(context.Background(), srv.Client(), srv.URL, []string{"GC=F"})
	if err != nil || got["GC=F"].EUR != "3000" || got["GC=F"].Symbol != "GC=F" {
		t.Fatalf("got %+v, %v", got, err)
	}
}
