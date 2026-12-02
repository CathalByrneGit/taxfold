package ingest

import (
	"strings"
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/model"
)

func TestRevolutTrading(t *testing.T) {
	res, err := Parse(readTestdata(t, "revolut_trading_2026.csv"), "")
	if err != nil {
		t.Fatal(err)
	}
	if res.Profile != "revolut-trading" || !res.Verified || len(res.Trades) != 3 || len(res.Records) != 5 || res.Skipped != 1 {
		t.Fatalf("result: profile %s verified %v trades %d records %d skipped %d", res.Profile, res.Verified, len(res.Trades), len(res.Records), res.Skipped)
	}
	buy := res.Trades[0]
	if buy.Asset != "EXMA" || buy.Side != model.Buy || buy.Qty != model.QtyScale/2 || buy.Total.Minor != 6522 || buy.Total.Currency != "EUR" || buy.Key == "" {
		t.Fatalf("buy = %+v", buy) // USD 75 / 1.15 = EUR 65.217... -> 65.22
	}
	sell := res.Trades[2]
	if sell.Side != model.Sell || sell.Total.Minor != 3200 {
		t.Fatalf("sell = %+v", sell)
	}
	want := map[string]struct {
		minor int64
		kind  model.Kind
	}{
		"CASH TOP-UP":     {17241, model.KindTransfer},
		"DIVIDEND EXMA":   {100, model.KindUnknown}, // left to the classification rules
		"CUSTODY FEE":     {-10, model.KindFee},
		"MERGER - CASH":   {5000, model.KindUnknown},
		"CASH WITHDRAWAL": {-5000, model.KindTransfer},
	}
	for _, r := range res.Records {
		for prefix, w := range want {
			if strings.HasPrefix(r.Description, prefix) {
				if r.Amount.Minor != w.minor || r.Amount.Currency != "EUR" || r.Kind != w.kind || !strings.Contains(r.Description, "USD/EUR") {
					t.Errorf("%s: %+v", prefix, r)
				}
				delete(want, prefix)
			}
		}
	}
	if len(want) != 0 {
		t.Errorf("records not found: %v", want)
	}
	joined := strings.Join(res.Warnings, "\n")
	for _, part := range []string{"rows 2, 3, 6: this export does not show commissions", "row 4: dividends are usually paid after foreign", "row 7: cash paid for shares", "row 8: MERGER - STOCK EXMC"} {
		if !strings.Contains(joined, part) {
			t.Errorf("warnings lack %q:\n%s", part, joined)
		}
	}
	bad := "Date,Ticker,Type,Quantity,Price per share,Total Amount,Currency,FX Rate\n2026-01-12T14:30:00Z,EXMA,BUY - MARKET,0.5,USD 150,USD 75,USD,\n"
	if _, err := Parse([]byte(bad), ""); err == nil || !strings.Contains(err.Error(), "fx rate") {
		t.Fatalf("missing FX rate must be an error, got %v", err)
	}
}
