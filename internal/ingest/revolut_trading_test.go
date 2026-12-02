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
	if strings.Contains(strings.Join(res.Warnings, "\n"), "commission") {
		t.Errorf("totals include commissions; no warning is due: %v", res.Warnings)
	}
	for _, part := range []string{"row 4: dividends are usually paid after foreign", "EXMC takeover for cash on 2026-09-20: treated as a sale of 2 shares for EUR 50.00"} {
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

// Rows from the all-time export: Revolut's 2023 move of every position to
// its Lithuanian company (a holdings check, not a sale), the matching cash
// move, a position closed for cash, and a dividend-tax correction pair.
func TestRevolutTradingHistory(t *testing.T) {
	const header = "Date,Ticker,Type,Quantity,Price per share,Total Amount,Currency,FX Rate\n"
	csv := header +
		"2022-01-10T10:00:00.000001Z,EXMA,BUY - MARKET,2,USD 50,USD 100,USD,1.0000\n" +
		"2022-01-11T10:00:00.000001Z,EXMD,BUY - MARKET,8,USD 1,USD 8,USD,1.0000\n" +
		"2022-06-01T10:00:00.000001Z,EXMD,STOCK SPLIT,-7,,USD 0,USD,1.0000\n" +
		"2023-08-06T08:56:25.530602Z,EXMA,TRANSFER FROM REVOLUT TRADING LTD TO REVOLUT SECURITIES EUROPE UAB,2,,USD 0,USD,1.1000\n" +
		"2023-08-06T08:56:25.533929Z,EXMD,TRANSFER FROM REVOLUT TRADING LTD TO REVOLUT SECURITIES EUROPE UAB,1,,USD 0,USD,1.1000\n" +
		"2023-08-06T08:56:25.536216Z,EXSP,TRANSFER FROM REVOLUT TRADING LTD TO REVOLUT SECURITIES EUROPE UAB,0.5,,USD 0,USD,1.1000\n" +
		"2023-08-06T08:56:25.635909Z,,TRANSFER FROM REVOLUT BANK UAB TO REVOLUT SECURITIES EUROPE UAB,,,USD 11.00,USD,1.1000\n" +
		"2024-03-29T14:25:10.132096Z,EXMD,POSITION CLOSURE,,,USD 0.06,USD,1.0000\n" +
		"2025-07-02T19:12:06.649367Z,EXMA,DIVIDEND TAX (CORRECTION),,,USD -0.03,USD,1.0000\n" +
		"2025-07-02T19:12:06.729636Z,EXMA,DIVIDEND TAX (CORRECTION),,,USD 0.03,USD,1.0000\n"
	res, err := Parse([]byte(csv), "")
	if err != nil {
		t.Fatal(err)
	}
	if res.Skipped != 3 {
		t.Errorf("skipped = %d, want the 3 share moves", res.Skipped)
	}
	var closure *model.Trade
	for i, tr := range res.Trades {
		if tr.Side == model.Close {
			closure = &res.Trades[i]
		}
	}
	if closure == nil || closure.Asset != "EXMD" || closure.Qty != 0 || closure.Total.Minor != 6 {
		t.Fatalf("closure = %+v", closure)
	}
	var transfer, net int
	for _, r := range res.Records {
		if r.Kind == model.KindTransfer && r.Amount.Minor == 1000 {
			transfer++
		}
		if strings.Contains(r.Description, "DIVIDEND TAX") {
			net += int(r.Amount.Minor)
		}
	}
	if transfer != 1 || net != 0 || len(res.Records) != 3 {
		t.Fatalf("records = %+v", res.Records)
	}
	joined := strings.Join(res.Warnings, "\n")
	for _, part := range []string{
		"EXSP: Revolut moved 0.5 shares on 2023-08-06, but this file's rows give 0",
		"2 of 3 holdings Revolut moved on 2023-08-06 match",
		"closed the position for cash",
		"correction and its reversal cancel out",
	} {
		if !strings.Contains(joined, part) {
			t.Errorf("warnings lack %q:\n%s", part, joined)
		}
	}
	// A holding the rows give but Revolut did not move is reported too.
	extra := header +
		"2022-01-10T10:00:00.000001Z,EXMA,BUY - MARKET,2,USD 50,USD 100,USD,1.0000\n" +
		"2022-01-10T10:00:00.000002Z,EXMB,BUY - MARKET,3,USD 5,USD 15,USD,1.0000\n" +
		"2023-08-06T08:56:25.530602Z,EXMA,TRANSFER FROM REVOLUT TRADING LTD TO REVOLUT SECURITIES EUROPE UAB,2,,USD 0,USD,1.1000\n"
	if res, err = Parse([]byte(extra), ""); err != nil {
		t.Fatal(err)
	}
	if joined := strings.Join(res.Warnings, "\n"); !strings.Contains(joined, "not these, which your rows say you held: EXMB (3)") {
		t.Errorf("warnings:\n%s", joined)
	}
}
