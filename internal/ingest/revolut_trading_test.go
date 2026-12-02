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
	if res.Profile != "revolut-trading" || !res.Verified || len(res.Trades) != 4 || len(res.Records) != 4 || res.Skipped != 0 {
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
	// The EXMC merger (cash and 2 shares removed in the same second) is a cash takeover: a sale.
	takeover := res.Trades[3]
	if takeover.Asset != "EXMC" || takeover.Side != model.Sell || takeover.Qty != 2*model.QtyScale || takeover.Total.Minor != 5000 {
		t.Fatalf("takeover = %+v", takeover)
	}
	want := map[string]struct {
		minor int64
		kind  model.Kind
	}{
		"CASH TOP-UP":     {17241, model.KindTransfer},
		"DIVIDEND EXMA":   {100, model.KindUnknown}, // left to the classification rules
		"CUSTODY FEE":     {-10, model.KindFee},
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
	for _, part := range []string{"rows 2, 3, 6: this export does not show commissions", "row 4: dividends are usually paid after foreign", "EXMC takeover for cash on 2026-09-20: treated as a sale of 2 shares for EUR 50.00"} {
		if !strings.Contains(joined, part) {
			t.Errorf("warnings lack %q:\n%s", part, joined)
		}
	}
	// A merger paying cash and new shares is not a plain sale: the old and new
	// holdings stay as actions for the person, and the cash is unclassified.
	// A split keeps its cost.
	const header = "Date,Ticker,Type,Quantity,Price per share,Total Amount,Currency,FX Rate\n"
	mixed := header +
		"2026-11-17T16:25:52.267066Z,OLDCO,MERGER - CASH,,,USD 90.00,USD,1.2000\n" +
		"2026-11-17T16:25:52.372291Z,NEWCO,MERGER - STOCK,0.5,,USD 0,USD,1.2000\n" +
		"2026-11-17T16:25:52.432787Z,OLDCO,MERGER - STOCK,-1.5,,USD 0,USD,1.2000\n" +
		"2026-12-01T09:00:00.000001Z,SPLT,STOCK SPLIT,9,,USD 0,USD,1.2000\n"
	res, err = Parse([]byte(mixed), "")
	if err != nil {
		t.Fatal(err)
	}
	sides := map[string]model.Side{}
	for _, tr := range res.Trades {
		sides[tr.Asset] = tr.Side
	}
	if sides["OLDCO"] != model.Action || sides["NEWCO"] != model.Action || sides["SPLT"] != model.Split || len(res.Records) != 1 || res.Records[0].Kind != model.KindUnknown {
		t.Fatalf("mixed merger / split: trades %+v records %+v", res.Trades, res.Records)
	}
	bad := "Date,Ticker,Type,Quantity,Price per share,Total Amount,Currency,FX Rate\n2026-01-12T14:30:00Z,EXMA,BUY - MARKET,0.5,USD 150,USD 75,USD,\n"
	if _, err := Parse([]byte(bad), ""); err == nil || !strings.Contains(err.Error(), "fx rate") {
		t.Fatalf("missing FX rate must be an error, got %v", err)
	}
}
