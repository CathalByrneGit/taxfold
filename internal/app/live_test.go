package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/CathalByrneGit/taxfold/internal/model"
)

func TestLivePrices(t *testing.T) {
	calls, down := 0, false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.RawQuery != "" {
			t.Errorf("request names something: %s", r.URL)
		}
		switch {
		case down:
			http.Error(w, "no", http.StatusBadGateway)
		case r.URL.Path == "/AssetPairs":
			w.Write([]byte(`{"error":[],"result":{"XXBTZEUR":{"wsname":"XBT/EUR"},"XBTUSD":{"wsname":"XBT/USD"},"EXNEUR":{"wsname":"EXN/EUR"}}}`))
		default:
			w.Write([]byte(`{"error":[],"result":{"XXBTZEUR":{"c":["61234.50000","1"]},"XBTUSD":{"c":["70000","1"]},"EXNEUR":{"c":["12.34000","1"]}}}`))
		}
	}))
	defer srv.Close()

	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.PriceSource = srv.URL
	a.Now = func() time.Time { return time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC) }
	raw, err := os.ReadFile("../../testdata/revolut_crypto_2026.csv")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Import("crypto.csv", raw, ""); err != nil {
		t.Fatal(err)
	}
	coin := func() PlanHolding {
		t.Helper()
		p, err := a.Plan(2026)
		if err != nil {
			t.Fatal(err)
		}
		for _, h := range p.Holdings {
			if h.Asset == "EXN" {
				return h
			}
		}
		t.Fatalf("no EXN holding: %+v", p.Holdings)
		return PlanHolding{}
	}
	report := func() string {
		t.Helper()
		r, err := a.Report(2026)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(r)
		return string(b)
	}

	if _, err := a.UpdateLivePrices(context.Background()); err == nil || calls != 0 {
		t.Fatalf("off by default must not go online: err %v, %d calls", err, calls)
	}
	before := report()
	if err := a.SetLivePrices(true); err != nil {
		t.Fatal(err)
	}
	if h := coin(); h.Price != "" || calls != 0 {
		t.Fatalf("reading the plan must not fetch: %+v, %d calls", h, calls)
	}
	got, err := a.UpdateLivePrices(context.Background())
	if err != nil || got.Prices["BTC"] != "61234.5" || got.Prices["EXN"] != "12.34" || len(got.Prices) != 2 {
		t.Fatalf("update: %+v, %v", got, err)
	}
	if h := coin(); h.Price != "12.34" || h.PriceID != "Kraken" || h.Value == nil {
		t.Fatalf("live price not on the plan: %+v", h)
	}
	if after := report(); after != before {
		t.Fatal("fetching live prices changed the tax report")
	}

	down = true
	if _, err := a.UpdateLivePrices(context.Background()); err == nil {
		t.Fatal("want an error when Kraken is down")
	}
	if h := coin(); h.Price != "12.34" {
		t.Fatalf("a failed refresh must keep the old price: %+v", h)
	}

	if _, err := a.AddPrice(model.Price{Asset: "EXN", EUR: "50000", From: "2026-01-01", To: "2026-12-31", Note: "mine"}); err != nil {
		t.Fatal(err)
	}
	if h := coin(); h.Price != "50000" || h.PriceID == "Kraken" {
		t.Fatalf("a price the person entered must win: %+v", h)
	}
}
