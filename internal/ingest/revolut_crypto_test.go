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
		asset string
		side  model.Side
		qty   int64
		total int64
		cur   string
	}
	wants := []want{
		{"2026-01-05", "EXC", model.Buy, 10 * model.QtyScale, 10250, "EUR"}, // fee added to cost
		{"2026-01-06", "EXC", model.Reward, model.QtyScale / 100, 0, "EUR"},
		{"2026-01-08", "EXD", model.Buy, 100 * model.QtyScale, 10200, "USD"}, // converted in the report
		{"2026-09-14", "EXC", model.Reward, model.QtyScale / 2, 0, "EUR"},    // "Sept"
		{"2026-11-02", "EXC", model.Sell, 4 * model.QtyScale, 5900, "EUR"},   // fee taken from proceeds
		{"2026-11-03", "EXC", model.Action, -model.QtyScale, 0, "EUR"},
		{"2026-11-04", "EXN", model.Rename, 0, 0, "EUR"}, // the migration pair
	}
	if len(res.Trades) != len(wants) {
		t.Fatalf("trades = %+v", res.Trades)
	}
	for i, w := range wants {
		tr := res.Trades[i]
		if tr.Date != w.date || tr.Side != w.side || tr.Qty != w.qty || tr.Total.Minor != w.total || tr.Total.Currency != w.cur ||
			tr.Class != model.ClassCrypto || tr.Asset != w.asset || tr.Key == "" {
			t.Errorf("trade %d = %+v, want %+v", i, tr, w)
		}
	}
	if from := res.Trades[len(res.Trades)-1].From; from != "EXC" {
		t.Errorf("rename from %q", from)
	}
	joined := strings.Join(res.Warnings, "\n")
	for _, part := range []string{"row 4: priced in US dollars with no exchange rate", "rows 3, 6: staking or unstaking", "rows 2, 5: rewards", "row 8: coins sent out", "EXC to EXN on 2026-11-04"} {
		if !strings.Contains(joined, part) {
			t.Errorf("warnings lack %q:\n%s", part, joined)
		}
	}
}
