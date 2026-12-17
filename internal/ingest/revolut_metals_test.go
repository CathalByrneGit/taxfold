package ingest

import (
	"strings"
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/model"
)

// The shape of Revolut's metals rows, as pasted on 2026-12-17.
const metalsCSV = `Type,Product,Started Date,Completed Date,Description,Amount,Fee,Currency,State,Balance
Exchange,Current,2023-01-03 03:40:33,2023-01-03 03:40:33,Exchanged to XAU,0.288726,0.004331,XAU,COMPLETED,0.284395
Transfer,Current,2023-03-29 17:44:03,2023-03-29 17:44:03,Balance migration to another region or legal entity,-0.284395,0,XAU,COMPLETED,0
Transfer,Current,2023-03-29 17:44:03,2023-03-29 17:44:03,Balance migration to another region or legal entity,0.284395,0,XAU,COMPLETED,0.284395
Exchange,Current,2026-08-27 05:06:35,2026-08-27 05:06:35,Exchanged to XAU,0.124209,0.00123,XAU,COMPLETED,0.407374
Exchange,Current,2026-08-27 05:07:10,2026-08-27 05:07:10,Exchanged to XAG,4.984314,0.053665,XAG,COMPLETED,4.930649
`

func TestRevolutMetals(t *testing.T) {
	res, err := Parse([]byte(metalsCSV), "")
	if err != nil {
		t.Fatal(err)
	}
	if res.Profile != "revolut" || len(res.Records) != 0 || len(res.Trades) != 3 || res.Skipped != 2 {
		t.Fatalf("profile %s, %d records, %d trades, %d skipped", res.Profile, len(res.Records), len(res.Trades), res.Skipped)
	}
	// Quantity held is the amount less the fee: it must agree with the
	// Balance column (0.284395, then 0.284395 + 0.122979 = 0.407374).
	want := []struct {
		asset string
		qty   int64
	}{{"XAU", 28439500}, {"XAU", 12297900}, {"XAG", 493064900}}
	for i, w := range want {
		g := res.Trades[i]
		if g.Asset != w.asset || g.Qty != w.qty || g.Side != model.Buy || g.Class != model.ClassCommodity || g.Total.Minor != 0 {
			t.Errorf("trade %d = %+v, want %s %d", i, g, w.asset, w.qty)
		}
	}
	all := strings.Join(res.Warnings, "\n")
	for _, s := range []string{"no euro amount", "another region or legal entity"} {
		if !strings.Contains(all, s) {
			t.Errorf("no warning about %q in:\n%s", s, all)
		}
	}
}

func TestRevolutMetalsSaleIsFlaggedNotLost(t *testing.T) {
	csv := metalsCSV + "Exchange,Current,2026-09-01 10:00:00,2026-09-01 10:00:00,Exchanged from XAU,-0.1,0,XAU,COMPLETED,0.307374\n"
	res, err := Parse([]byte(csv), "")
	if err != nil {
		t.Fatal(err)
	}
	last := res.Trades[len(res.Trades)-1]
	if last.Side != model.Action || last.Qty != -10000000 {
		t.Fatalf("a metal leaving the account must stay visible: %+v", last)
	}
}

func TestRevolutCashStillCash(t *testing.T) {
	csv := "Type,Product,Started Date,Completed Date,Description,Amount,Fee,Currency,State,Balance\n" +
		"TOPUP,Current,2026-01-03 09:00:00,2026-01-03 09:00:05,Top-up,500.00,0.00,EUR,COMPLETED,500.00\n" +
		"Exchange,Current,2026-01-04 09:00:00,2026-01-04 09:00:05,Exchanged to XAU,0.5,0,XAU,COMPLETED,0.5\n"
	res, err := Parse([]byte(csv), "")
	if err != nil || len(res.Records) != 1 || len(res.Trades) != 1 {
		t.Fatalf("records %d, trades %d, err %v", len(res.Records), len(res.Trades), err)
	}
}
