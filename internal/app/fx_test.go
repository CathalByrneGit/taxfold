package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/juris/ie"
	"github.com/CathalByrneGit/taxfold/internal/store/storetest"
)

func hasFlagPrefix(res *ie.Result, prefix string) bool {
	for _, f := range res.Flags {
		if strings.HasPrefix(f.ID, prefix) {
			return true
		}
	}
	return false
}

// A crypto buy priced in dollars is left out (and flagged) until the person
// fetches ECB rates, then converted at the rate for its date.
func TestTradesConvertedAtECBRates(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if _, err := a.Import("crypto.csv", storetest.Fixture(t, "revolut_crypto_2026.csv"), ""); err != nil {
		t.Fatal(err)
	}
	if st := a.FXStatus(); st.Loaded || st.NonEUR != 1 || st.Missing != 1 {
		t.Fatalf("status before = %+v", st)
	}
	res, err := a.Report(2026)
	if err != nil {
		t.Fatal(err)
	}
	if !hasFlagPrefix(res, "fx.missing.") {
		t.Fatalf("no fx.missing flag: %+v", res.Flags)
	}

	// Synthetic rates: the buy on Thursday 2026-01-08 has no rate that day
	// and takes Wednesday's.
	rates := "Date,USD,JPY,\n2026-01-09,1.3000,180,\n2026-01-07,1.2000,180,\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(rates)) }))
	defer srv.Close()
	a.HTTP, a.FXSource = srv.Client(), srv.URL+"/eurofxref-hist.zip"
	st, err := a.UpdateFX(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !st.Loaded || st.Missing != 0 || st.First != "2026-01-07" || st.Last != "2026-01-09" || st.Source != a.FXSource {
		t.Fatalf("status after = %+v", st)
	}
	if res, err = a.Report(2026); err != nil {
		t.Fatal(err)
	}
	if hasFlagPrefix(res, "fx.missing.") {
		t.Fatalf("still missing: %+v", res.Flags)
	}
	var rule *ie.Value
	for i, v := range res.Rules {
		if v.ID == "fx.ecb" {
			rule = &res.Rules[i]
		}
	}
	if rule == nil || rule.Value != 1 || !strings.Contains(rule.Label, st.SHA256[:12]) {
		t.Fatalf("fx rule = %+v", rule)
	}
	// USD 102.00 at 1.2000 per euro = EUR 85.00, now a lot that the report
	// would match; check via the converted trades directly.
	trades, _, _, err := a.toEUR(a.S.Trades())
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, tr := range trades {
		if tr.Asset == "EXD" {
			found = tr.Total.Currency == "EUR" && tr.Total.Minor == 8500
		}
	}
	if !found {
		t.Fatalf("EXD buy not converted: %+v", trades)
	}
	if _, err := a.ImportFX("bad.csv", []byte("not rates")); err == nil {
		t.Fatal("bad rates file accepted")
	}
	if a.FXStatus().SHA256 != st.SHA256 {
		t.Fatal("a bad file replaced the good one")
	}
}
