package ingest

import (
	"strings"
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/model"
)

func TestRevolutCrypto(t *testing.T) {
	res, err := Parse(readTestdata(t, "revolut_crypto_2026.csv"), "")
	if err != nil {
		t.Fatal(err)
	}
	if res.Profile != "revolut-crypto" || len(res.Records) != 0 || res.Skipped != 3 {
		t.Fatalf("profile %s, %d records, %d skipped", res.Profile, len(res.Records), res.Skipped)
	}
	type want struct {
		date  string
		side  model.Side
		qty   int64
		total int64
	}
	wants := []want{
		{"2026-01-05", model.Buy, 10 * model.QtyScale, 10250}, // fee added to cost
		{"2026-01-06", model.Reward, model.QtyScale / 100, 0},
		{"2026-09-14", model.Reward, model.QtyScale / 2, 0},  // "Sept"
		{"2026-11-02", model.Sell, 4 * model.QtyScale, 5900}, // fee taken from proceeds
		{"2026-11-03", model.Action, -model.QtyScale, 0},
	}
	if len(res.Trades) != len(wants) {
		t.Fatalf("trades = %+v", res.Trades)
	}
	for i, w := range wants {
		tr := res.Trades[i]
		if tr.Date != w.date || tr.Side != w.side || tr.Qty != w.qty || tr.Total.Minor != w.total || tr.Total.Currency != "EUR" ||
			tr.Class != model.ClassCrypto || tr.Asset != "EXC" || tr.Key == "" {
			t.Errorf("trade %d = %+v, want %+v", i, tr, w)
		}
	}
	joined := strings.Join(res.Warnings, "\n")
	for _, part := range []string{"row 4: priced in US dollars", "rows 3, 6: staking or unstaking", "rows 2, 5: rewards", "row 8: coins sent out"} {
		if !strings.Contains(joined, part) {
			t.Errorf("warnings lack %q:\n%s", part, joined)
		}
	}
}
