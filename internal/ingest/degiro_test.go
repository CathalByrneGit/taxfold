package ingest

import (
	"strings"
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/model"
)

func TestDEGIROPortfolio(t *testing.T) {
	res, err := Parse(readTestdata(t, "degiro_portfolio_2026.csv"), "")
	if err != nil {
		t.Fatal(err)
	}
	if res.Profile != "degiro-portfolio" || len(res.Records) != 0 || len(res.Trades) != 0 || len(res.Positions) != 2 {
		t.Fatalf("result = %+v", res)
	}
	p := res.Positions[1]
	if p.Asset != "IE00SYNTH020" || p.Qty != 4*model.QtyScale || p.Value.Minor != 40000 || p.Class != model.ClassFund {
		t.Fatalf("fund position = %+v", p)
	}
	if res.Positions[0].Class != model.ClassShare || res.Positions[0].Value.Minor != 9200 {
		t.Fatalf("share position = %+v", res.Positions[0])
	}
	joined := strings.Join(res.Warnings, "\n")
	for _, want := range []string{"a snapshot of 2 positions", "1 of them look like funds", "an IE fund from ISHARES"} {
		if !strings.Contains(joined, want) {
			t.Errorf("warnings lack %q:\n%s", want, joined)
		}
	}
}

func TestDEGIROTransactions(t *testing.T) {
	res, err := Parse(readTestdata(t, "degiro_transactions_2026.csv"), "")
	if err != nil {
		t.Fatal(err)
	}
	// The exchange move (no order ID, a buy and a sell at the same price) is dropped.
	if res.Profile != "degiro-transactions" || len(res.Trades) != 4 || res.Skipped != 2 {
		t.Fatalf("result = %+v", res)
	}
	for i, w := range []struct {
		date  string
		side  model.Side
		qty   int64
		total int64
		class model.AssetClass
	}{
		{"2026-11-02", model.Sell, 2 * model.QtyScale, 4700, model.ClassShare}, // Total EUR, net of AutoFX and fees
		{"2026-03-15", model.Buy, 3 * model.QtyScale, 28700, model.ClassFund},  // UCITS in the name
		{"2026-02-10", model.Buy, 6 * model.QtyScale, 11100, model.ClassShare}, // fees included
		{"2026-01-05", model.Buy, 1 * model.QtyScale, 9200, model.ClassFund},   // short name, same ISIN as the fund
	} {
		tr := res.Trades[i]
		if tr.Date != w.date || tr.Side != w.side || tr.Qty != w.qty || tr.Total.Minor != w.total || tr.Total.Currency != "EUR" || tr.Class != w.class || tr.ISIN == "" || tr.Key == "" {
			t.Errorf("trade %d = %+v", i, tr)
		}
	}
	joined := strings.Join(res.Warnings, "\n")
	for _, want := range []string{"treated as a fund (UCITS in its name)", "DEGIRO moved 1 holding(s) to another exchange", "IE00SYNTH020 on 2026-06-15", "row(s) 4, 6: a fund named differently"} {
		if !strings.Contains(joined, want) {
			t.Errorf("warnings lack %q:\n%s", want, joined)
		}
	}
}

func TestDEGIROAccount(t *testing.T) {
	res, err := Parse(readTestdata(t, "degiro_account_2026.csv"), "")
	if err != nil {
		t.Fatal(err)
	}
	if res.Profile != "degiro-account" {
		t.Fatalf("profile %s", res.Profile)
	}
	kinds := map[string]model.Record{}
	for _, r := range res.Records {
		kinds[strings.Fields(r.Description)[0]] = r
	}
	// Deposit, dividend (tax paired), connection fee, interest charged; the
	// trade leg, product change, cash sweep, zero interest and the wrapped
	// description line are skipped.
	if len(res.Records) != 4 {
		t.Fatalf("records = %+v", res.Records)
	}
	div := kinds["Dividend"]
	if div.Amount.Minor != 340 || div.Amount.Currency != "USD" || div.Withheld.Minor != 60 || div.Balance != nil {
		t.Fatalf("dividend = %+v", div)
	}
	if kinds["flatex"].Kind != model.KindTransfer || kinds["DEGIRO"].Kind != model.KindFee || kinds["Flatex"].Kind != model.KindFee || kinds["Flatex"].Amount.Minor != -2 {
		t.Fatalf("kinds: %+v", kinds)
	}
	joined := strings.Join(res.Warnings, "\n")
	for _, want := range []string{"trade cash legs are skipped", "1 dividend(s) had foreign tax withheld", "PRODUCT CHANGE", "flatexDEGIRO cash account are skipped"} {
		if !strings.Contains(joined, want) {
			t.Errorf("warnings lack %q:\n%s", want, joined)
		}
	}
}
