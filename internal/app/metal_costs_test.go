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

func TestReorgEstimateFromYahooAndECB(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.Now = func() time.Time { return time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC) }
	csv := "Date,Ticker,Type,Quantity,Price per share,Total Amount,Currency,FX Rate\n" +
		"2026-01-12T14:30:00.000000Z,OLDCO,BUY - MARKET,1.5,USD 120,USD 180,USD,1.2000\n" +
		"2026-11-17T16:25:52.267066Z,OLDCO,MERGER - CASH,,,USD 90.00,USD,1.2000\n" +
		"2026-11-17T16:25:52.372291Z,NEWCO,MERGER - STOCK,0.5,,USD 0,USD,1.2000\n" +
		"2026-11-17T16:25:52.432787Z,OLDCO,MERGER - STOCK,-1.5,,USD 0,USD,1.2000\n"
	if _, err := a.Import("trading.csv", []byte(csv), ""); err != nil {
		t.Fatal(err)
	}
	var symbols []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sym := strings.TrimPrefix(r.URL.Path, "/v8/finance/chart/")
		symbols = append(symbols, sym)
		if sym != "NEWCO" {
			http.NotFound(w, r)
			return
		}
		ts := time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC).Unix()
		fmt.Fprintf(w, `{"chart":{"result":[{"meta":{"currency":"USD","gmtoffset":0},"timestamp":[%d],"indicators":{"quote":[{"close":[120]}]}}]}}`, ts)
	}))
	defer srv.Close()
	a.SharePriceSource, a.HTTP = srv.URL, srv.Client()
	if err := a.SetSharePrices(true); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ImportFX("rates.csv", []byte("Date,USD,\n2026-11-17,1.2000,\n2026-01-12,1.2000,\n")); err != nil {
		t.Fatal(err)
	}
	res, err := a.EstimateReorgs(context.Background())
	if err != nil || len(res.Estimates) != 1 || len(res.Skipped) != 0 {
		t.Fatalf("estimates = %+v, %v", res, err)
	}
	e := res.Estimates[0]
	// 0.5 new shares at $120 is $60, which is 50 euro at 1.2; the cash is the
	// statement's own 90 dollars, 75 euro.
	if e.From != "OLDCO" || e.To != "NEWCO" || e.FromQty != "1.5" || e.ToQty != "0.5" || e.NewValue.EUR.Minor != 5000 || e.Cash.Minor != 7500 {
		t.Fatalf("estimate = %+v", e)
	}
	if !strings.Contains(e.Note, "Estimated, not from a broker notice") || !strings.Contains(e.Note, "NEWCO") {
		t.Fatalf("note = %q", e.Note)
	}
	if len(a.activeReorgs()) != 0 {
		t.Fatal("estimating saved something")
	}

	if _, err := a.ApplyReorgEstimates(context.Background()); err != nil {
		t.Fatal(err)
	}
	rs := a.activeReorgs()
	if len(rs) != 1 || rs[0].New.Minor != 5000 || rs[0].Cash.Minor != 7500 || rs[0].ToQty != 50000000 || !strings.Contains(rs[0].Note, "Estimated") {
		t.Fatalf("reorgs = %+v", rs)
	}
	// The cash payment is queued as sale proceeds for the person to apply.
	if q := a.S.Queue(); len(q) != 1 || q[0].To != model.KindProceeds {
		t.Fatalf("queue = %+v", q)
	}
	before := len(symbols)
	if again, err := a.EstimateReorgs(context.Background()); err != nil || len(again.Estimates) != 0 || len(symbols) != before {
		t.Fatalf("second run: %+v, %d new requests, %v", again, len(symbols)-before, err)
	}
}

func TestMergerCashIsNotOfferedToTheModel(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	csv := "Date,Ticker,Type,Quantity,Price per share,Total Amount,Currency,FX Rate\n" +
		"2026-01-12T14:30:00.000000Z,OLDCO,BUY - MARKET,1.5,USD 120,USD 180,USD,1.2000\n" +
		"2026-11-17T16:25:52.267066Z,OLDCO,MERGER - CASH,,,USD 90.00,USD,1.2000\n" +
		"2026-11-17T16:25:52.372291Z,NEWCO,MERGER - STOCK,0.5,,USD 0,USD,1.2000\n" +
		"2026-11-17T16:25:52.432787Z,OLDCO,MERGER - STOCK,-1.5,,USD 0,USD,1.2000\n"
	if _, err := a.Import("trading.csv", []byte(csv), ""); err != nil {
		t.Fatal(err)
	}
	if n := len(a.kindCandidates(2026)); n != 0 {
		t.Fatalf("%d merger payment(s) would be sent to the model", n)
	}
	if _, err := a.PrepareKindSuggestions(2026); err == nil || !strings.Contains(err.Error(), "Values page") {
		t.Fatalf("the error should point at the reorganisation: %v", err)
	}
	if v := a.ReviewView(2026); v.Unknown != 0 || v.Mergers != 1 {
		t.Fatalf("review = unknown %d, mergers %d", v.Unknown, v.Mergers)
	}
}
