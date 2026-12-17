package app

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/CathalByrneGit/taxfold/internal/model"
)

func TestMetalCostsFromYahooAndECB(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.Now = func() time.Time { return time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC) }
	if _, err := a.Import("account-statement.csv", []byte(metalsCSVForApp), ""); err != nil {
		t.Fatal(err)
	}
	// Daily closes: gold has a close the day before the first purchase, to
	// show the purchase day's own close is the one used.
	day := func(s string) int64 {
		d, _ := time.Parse("2006-01-02", s)
		return d.Add(12 * time.Hour).Unix()
	}
	closes := map[string]map[string]string{
		"GC=F": {"2022-12-30": "1800", "2023-01-03": "1840", "2026-08-27": "3400"},
		"SI=F": {"2026-08-27": "40"},
	}
	var requests int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		sym := strings.TrimPrefix(r.URL.Path, "/v8/finance/chart/")
		series, ok := closes[sym]
		if !ok || r.URL.Query().Get("period1") == "" {
			http.NotFound(w, r)
			return
		}
		// Days come back in order, as Yahoo gives them.
		var days, ts, cl []string
		for d := range series {
			days = append(days, d)
		}
		sort.Strings(days)
		for _, d := range days {
			ts, cl = append(ts, fmt.Sprint(day(d))), append(cl, series[d])
		}
		fmt.Fprintf(w, `{"chart":{"result":[{"meta":{"currency":"USD","gmtoffset":0},"timestamp":[%s],"indicators":{"quote":[{"close":[%s]}]}}]}}`,
			strings.Join(ts, ","), strings.Join(cl, ","))
	}))
	defer srv.Close()
	a.SharePriceSource, a.HTTP = srv.URL, srv.Client()

	if _, err := a.EstimateMetalCosts(context.Background()); err == nil || !strings.Contains(err.Error(), "turn on share prices") {
		t.Fatalf("went ahead with share prices off: %v", err)
	}
	if err := a.SetSharePrices(true); err != nil {
		t.Fatal(err)
	}
	if _, err := a.EstimateMetalCosts(context.Background()); err == nil || !strings.Contains(err.Error(), "fx update") {
		t.Fatalf("no ECB rates, but no prompt to fetch them: %v", err)
	}
	if _, err := a.ImportFX("rates.csv", []byte("Date,USD,\n2026-08-27,1.1700,\n2023-01-03,1.0600,\n")); err != nil {
		t.Fatal(err)
	}

	est, err := a.EstimateMetalCosts(context.Background())
	if err != nil || len(est) != 3 {
		t.Fatalf("estimates = %+v, %v", est, err)
	}
	// The first purchase: 0.288726 oz including the fee, at $1840 and 1.06.
	// 0.288726 * 1840 = $531.26, which is 501.19 euro; allow a cent either way.
	e := est[0]
	if e.Ounces != "0.288726" || e.USDPerOz != "1840" || e.PriceDate != "2023-01-03" || e.Rate != "1.0600" ||
		e.Total.Currency != "EUR" || e.Total.Minor < 50117 || e.Total.Minor > 50121 {
		t.Fatalf("first estimate = %+v", e)
	}
	if !strings.Contains(e.Note, "Estimated, not what you paid") || !strings.Contains(e.Note, "GC=F") {
		t.Fatalf("note = %q", e.Note)
	}
	if got := a.S.Trades()[0].Total.Minor; got != 0 {
		t.Fatalf("estimating changed a trade: %d", got)
	}

	applied, err := a.ApplyMetalCosts(context.Background())
	if err != nil || len(applied) != 3 {
		t.Fatalf("applied %d, %v", len(applied), err)
	}
	for _, tr := range a.trades() {
		if tr.Class == model.ClassCommodity && tr.Total.Minor == 0 {
			t.Fatalf("a purchase still has no cost: %+v", tr)
		}
	}
	// The import itself is unchanged, and a second run has nothing to do.
	if a.S.Trades()[0].Total.Minor != 0 {
		t.Fatal("the imported trade was overwritten")
	}
	before := requests
	if again, err := a.EstimateMetalCosts(context.Background()); err != nil || len(again) != 0 || requests != before {
		t.Fatalf("second run: %d estimates, %d new requests, %v", len(again), requests-before, err)
	}
	r, err := a.Report(2026)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range r.Flags {
		if strings.Contains(f.ID, "commodity.zero-cost") {
			t.Fatalf("still flagged after a cost was entered: %s", f.ID)
		}
	}
}
