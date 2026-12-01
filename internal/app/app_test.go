package app

import (
	"encoding/json"
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/store/storetest"
)

func TestRecordsInAndQueueKind(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if b, _ := json.Marshal(a.RecordsIn(2026, "")); string(b) != "[]" {
		t.Fatalf("empty year = %s, want [] (AGENTS.md #9)", b)
	}
	if b, _ := json.Marshal(a.TradesIn(2026)); string(b) != "[]" {
		t.Fatalf("empty trades = %s, want []", b)
	}
	if _, err := a.Import("aib.csv", storetest.Fixture(t, "aib_2026.csv"), ""); err != nil {
		t.Fatal(err)
	}
	all := a.RecordsIn(2026, "")
	divs := a.RecordsIn(2026, model.KindDividendForeign)
	if len(all) == 0 || len(divs) != 1 || len(a.RecordsIn(2025, "")) != 0 {
		t.Fatalf("all=%d dividends=%d", len(all), len(divs))
	}
	if err := a.QueueKind(divs[0].ID, "not_a_kind"); err == nil {
		t.Fatal("queued an invalid kind")
	}
	if err := a.QueueKind(divs[0].ID, "dividend_irish"); err != nil {
		t.Fatal(err)
	}
	if r, _ := a.S.Record(divs[0].ID); r.Kind != model.KindDividendForeign {
		t.Fatal("QueueKind must not apply the change")
	}
}
