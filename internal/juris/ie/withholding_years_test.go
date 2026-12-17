package ie

import (
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/model"
)

func TestWithholdingChangesByYear(t *testing.T) {
	set := model.DefaultSettings()
	set.DividendWithholding = map[string]string{"Broker": "none"}
	set.DividendWithholdingFrom = map[string]map[int]string{"Broker": {2025: "US", 2027: "unknown"}}
	for _, c := range []struct {
		inst string
		year int
		want string
	}{
		{"Broker", 2022, "none"},
		{"Broker", 2024, "none"},
		{"Broker", 2025, "US"},
		{"Broker", 2026, "US"},
		{"Broker", 2027, ""},
		{"Broker", 2030, ""},
		{"Other", 2026, ""},
	} {
		if got := set.WithholdingFor(c.inst, c.year); got != c.want {
			t.Errorf("%s in %d: got %q, want %q", c.inst, c.year, got, c.want)
		}
	}

	// The computation uses the answer for the dividend's year.
	set.DividendWithholdingFrom = map[string]map[int]string{"Broker": {2026: "US"}}
	res, err := Compute(2026, []model.Record{foreignDiv("d", "Broker", 8500, 0)}, nil, set)
	if err != nil {
		t.Fatal(err)
	}
	if f, ok := res.Figure("dividends.foreign.tax_withheld"); !ok || f.Amount.Minor != 1500 {
		t.Fatalf("credit = %+v, %v", f, ok)
	}
}
