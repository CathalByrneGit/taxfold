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

func TestDividendWithholdingSetting(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if _, err := a.Import("rt.csv", storetest.Fixture(t, "revolut_trading_2026.csv"), ""); err != nil {
		t.Fatal(err)
	}
	if got := a.DividendInstitutions(); len(got) != 1 || got[0] != "Revolut" {
		t.Fatalf("dividend institutions = %v", got)
	}
	for _, c := range []struct{ in, want string }{{"us", "US"}, {"none", "none"}, {"unknown", ""}} {
		if err := a.SetDividendWithholding("Revolut", c.in); err != nil {
			t.Fatal(err)
		}
		if got := a.S.Settings().DividendWithholding["Revolut"]; got != c.want {
			t.Errorf("%s: stored %q, want %q", c.in, got, c.want)
		}
	}
	if err := a.SetDividendWithholding("Revolut", "ZZ"); err == nil {
		t.Error("a country without a treaty rate must be refused")
	}
}
