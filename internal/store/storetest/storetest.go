// Package storetest is the conformance suite every store backend must pass
// (Kishtin pattern). A backend's test calls Run with a function that opens
// the backend in a directory.
package storetest

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/classify"
	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/store"
)

// Opener opens (or reopens) a backend rooted at dir.
type Opener func(t *testing.T, dir string) store.Store

// Fixture reads a file from the repository's testdata directory.
func Fixture(t *testing.T, name string) []byte {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("testdata: go.mod not found above working directory")
		}
		dir = parent
	}
	b, err := os.ReadFile(filepath.Join(dir, "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Snapshot is everything a store holds, for comparing backends.
type Snapshot struct {
	Files    []store.File
	Records  []model.Record
	Trades   []model.Trade
	Queue    []store.Edit
	History  []store.Edit
	Settings model.Settings
}

// Take reads a full snapshot.
func Take(s store.Store) Snapshot {
	return Snapshot{s.Files(), s.Records(), s.Trades(), s.Queue(), s.History(), s.Settings()}
}

// Populate fills a store with every fixture, classifications, an applied
// edit, a pending edit and non-default settings.
func Populate(t *testing.T, s store.Store) {
	t.Helper()
	for _, f := range []string{"aib_2026.csv", "revolut_2026.csv", "trades_2026.csv", "funds_2026.csv", "raisin_2026.csv", "bunq_2026.csv", "broker_cash_2026.csv"} {
		if _, err := s.Import(f, Fixture(t, f), ""); err != nil {
			t.Fatalf("import %s: %v", f, err)
		}
	}
	if _, err := s.ApplyRules(classify.Suggest); err != nil {
		t.Fatal(err)
	}
	recs := s.Records()
	if len(recs) < 2 {
		t.Fatalf("fixtures gave %d records", len(recs))
	}
	if err := s.QueueEdit(recs[0].ID, model.KindTransfer); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApplyQueue(); err != nil {
		t.Fatal(err)
	}
	if err := s.QueueEdit(recs[1].ID, model.KindUnknown); err != nil {
		t.Fatal(err)
	}
	set := s.Settings()
	set.MarginalRateBps = 4000
	set.ExitTaxRateBps = 3500
	set.DIRTAtSource["AIB"] = model.Yes
	set.DIRTAtSource["Revolut"] = model.No
	if err := s.UpdateSettings(set); err != nil {
		t.Fatal(err)
	}
}

// Run runs the conformance suite.
func Run(t *testing.T, open Opener) {
	reopen := func(t *testing.T, s store.Store, dir string) store.Store {
		t.Helper()
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
		s2 := open(t, dir)
		t.Cleanup(func() { s2.Close() })
		return s2
	}
	fresh := func(t *testing.T) (store.Store, string) {
		dir := t.TempDir()
		s := open(t, dir)
		t.Cleanup(func() { s.Close() })
		return s, dir
	}

	t.Run("Prices", func(t *testing.T) {
		s, dir := fresh(t)
		if _, ok := s.LatestPrices(store.SourceKraken); ok {
			t.Fatal("prices in an empty store")
		}
		snap := func(at, eur string) store.PriceSnapshot {
			return store.PriceSnapshot{Source: store.SourceKraken, Fetched: at, Prices: map[string]store.PriceQuote{"BTC": {EUR: eur}}, Missed: []string{"X"}}
		}
		for i := 0; i < 25; i++ {
			if err := s.SavePrices(snap(fmt.Sprintf("2026-12-17T00:%02d:00Z", i), fmt.Sprint(i))); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.SavePrices(store.PriceSnapshot{Source: store.SourceYahoo, Fetched: "2026-12-17T01:00:00Z",
			Prices: map[string]store.PriceQuote{"US4592001014": {EUR: "250.6036", Symbol: "IBM"}}}); err != nil {
			t.Fatal(err)
		}
		s = reopen(t, s, dir)
		got, ok := s.LatestPrices(store.SourceKraken)
		if !ok || got.Fetched != "2026-12-17T00:24:00Z" || got.Prices["BTC"].EUR != "24" || len(got.Missed) != 1 {
			t.Fatalf("latest kraken = %+v", got)
		}
		if y, _ := s.LatestPrices(store.SourceYahoo); y.Prices["US4592001014"].Symbol != "IBM" || len(y.Missed) != 0 {
			t.Fatalf("yahoo = %+v", y)
		}
		if err := s.SavePrices(store.PriceSnapshot{}); err == nil {
			t.Fatal("an empty snapshot was saved")
		}
	})

	t.Run("EmptyStore", func(t *testing.T) {
		s, _ := fresh(t)
		if s.Files() == nil || s.Records() == nil || s.Trades() == nil || s.Queue() == nil || s.History() == nil {
			t.Fatal("lists must be empty, not nil (AGENTS.md #9)")
		}
		if got, want := s.Settings(), model.DefaultSettings(); !reflect.DeepEqual(got, want) {
			t.Fatalf("settings = %+v, want defaults %+v", got, want)
		}
		if _, ok := s.Record("nope"); ok {
			t.Fatal("found a record in an empty store")
		}
		if n, err := s.ApplyQueue(); err != nil || n != 0 {
			t.Fatalf("apply empty queue = %d, %v", n, err)
		}
	})

	t.Run("ImportIsIdempotentAndPersists", func(t *testing.T) {
		s, dir := fresh(t)
		raw := Fixture(t, "revolut_2026.csv")
		out, err := s.Import("revolut_2026.csv", raw, "")
		if err != nil || out.Duplicate {
			t.Fatalf("first import: dup=%v err=%v", out != nil && out.Duplicate, err)
		}
		out, err = s.Import("renamed.csv", raw, "")
		if err != nil || !out.Duplicate {
			t.Fatalf("second import should be a duplicate, err=%v", err)
		}
		if out.Result.FileHash == "" || out.Result.Profile == "" {
			t.Fatalf("duplicate outcome lacks hash/profile: %+v", out.Result)
		}
		if n := len(s.Records()); n != 6 {
			t.Fatalf("records = %d, want 6", n)
		}
		files := s.Files()
		if len(files) != 1 || files[0].Name != "revolut_2026.csv" || files[0].Records != 6 || files[0].ImportedAt == "" {
			t.Fatalf("files = %+v", files)
		}
		s = reopen(t, s, dir)
		if n := len(s.Records()); n != 6 {
			t.Fatalf("after reopen records = %d, want 6", n)
		}
		if !reflect.DeepEqual(s.Files(), files) {
			t.Fatalf("files changed on reopen: %+v", s.Files())
		}
		if _, err := os.Stat(filepath.Join(store.BlobDir(dir), out.Result.FileHash)); err != nil {
			t.Fatalf("blob not stored: %v", err)
		}
	})

	t.Run("RejectsUnparseableFile", func(t *testing.T) {
		s, _ := fresh(t)
		if _, err := s.Import("x.csv", []byte{}, ""); err == nil {
			t.Fatal("empty file imported without error")
		}
		if len(s.Files()) != 0 {
			t.Fatal("failed import left a file entry")
		}
	})

	t.Run("RecordsAndTradesSorted", func(t *testing.T) {
		s, _ := fresh(t)
		Populate(t, s)
		recs := s.Records()
		for i := 1; i < len(recs); i++ {
			a, b := recs[i-1], recs[i]
			if a.Date > b.Date || (a.Date == b.Date && a.ID > b.ID) {
				t.Fatalf("records out of order at %d: %s/%s then %s/%s", i, a.Date, a.ID, b.Date, b.ID)
			}
		}
		trades := s.Trades()
		if len(trades) == 0 {
			t.Fatal("no trades imported")
		}
		for i := 1; i < len(trades); i++ {
			a, b := trades[i-1], trades[i]
			if a.Date > b.Date || (a.Date == b.Date && a.ID > b.ID) {
				t.Fatalf("trades out of order at %d", i)
			}
		}
		for _, r := range recs {
			got, ok := s.Record(r.ID)
			if !ok || !reflect.DeepEqual(got, r) {
				t.Fatalf("Record(%s) = %+v, %v; want %+v", r.ID, got, ok, r)
			}
		}
	})

	t.Run("UnqueueOne", func(t *testing.T) {
		s, dir := fresh(t)
		if _, err := s.Import("aib.csv", Fixture(t, "aib_2026.csv"), ""); err != nil {
			t.Fatal(err)
		}
		recs := s.Records()
		for _, r := range recs[:3] {
			if err := s.QueueEdit(r.ID, model.KindOtherIncome); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.UnqueueEdit(recs[1].ID); err != nil {
			t.Fatal(err)
		}
		if err := s.UnqueueEdit(recs[1].ID); err == nil {
			t.Error("dropping a change that is not queued must fail")
		}
		s = reopen(t, s, dir)
		q := s.Queue()
		if len(q) != 2 || q[0].RecordID != recs[0].ID || q[1].RecordID != recs[2].ID {
			t.Fatalf("queue after drop = %+v", q)
		}
		if r, _ := s.Record(recs[1].ID); r.Kind != recs[1].Kind || r.Version != recs[1].Version {
			t.Fatalf("dropped record changed: %+v", r)
		}
	})

	t.Run("QueueAppliesAndRulesRespectUser", func(t *testing.T) {
		s, dir := fresh(t)
		if _, err := s.Import("aib.csv", Fixture(t, "aib_2026.csv"), ""); err != nil {
			t.Fatal(err)
		}
		if _, err := s.ApplyRules(classify.Suggest); err != nil {
			t.Fatal(err)
		}
		if n, err := s.ApplyRules(classify.Suggest); err != nil || n != 0 {
			t.Fatalf("second ApplyRules changed %d records, %v; want 0", n, err)
		}
		var div model.Record
		for _, r := range s.Records() {
			if r.Kind == model.KindDividendForeign {
				div = r
			}
		}
		if div.ID == "" {
			t.Fatal("dividend not classified by rules")
		}
		if err := s.QueueEdit(div.ID, model.KindDividendIrish); err != nil {
			t.Fatal(err)
		}
		if r, _ := s.Record(div.ID); r.Kind != model.KindDividendForeign {
			t.Fatal("queued edit must not apply before confirmation")
		}
		s = reopen(t, s, dir)
		if q := s.Queue(); len(q) != 1 || q[0].From != model.KindDividendForeign || q[0].To != model.KindDividendIrish {
			t.Fatalf("queue after reopen = %+v", q)
		}
		if n, err := s.ApplyQueue(); err != nil || n != 1 {
			t.Fatalf("apply = %d, %v", n, err)
		}
		if _, err := s.ApplyRules(classify.Suggest); err != nil {
			t.Fatal(err)
		}
		check := func(s store.Store) {
			t.Helper()
			r, _ := s.Record(div.ID)
			if r.Kind != model.KindDividendIrish || r.KindBy != "user" || r.Version != 2 {
				t.Fatalf("got kind=%s by=%s v=%d", r.Kind, r.KindBy, r.Version)
			}
			h := s.History()
			if len(h) != 1 || len(s.Queue()) != 0 || h[0].RecordID != div.ID || h[0].To != model.KindDividendIrish {
				t.Fatalf("history=%+v queue=%+v", h, s.Queue())
			}
		}
		check(s)
		check(reopen(t, s, dir))
	})

	t.Run("QueueReplaceKeepsOrder", func(t *testing.T) {
		s, _ := fresh(t)
		if _, err := s.Import("aib.csv", Fixture(t, "aib_2026.csv"), ""); err != nil {
			t.Fatal(err)
		}
		recs := s.Records()
		if err := s.QueueEdit("missing", model.KindTransfer); err == nil {
			t.Fatal("queued an edit for a record that does not exist")
		}
		for _, id := range []string{recs[2].ID, recs[0].ID, recs[1].ID} {
			if err := s.QueueEdit(id, model.KindTransfer); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.QueueEdit(recs[0].ID, model.KindUnknown); err != nil {
			t.Fatal(err)
		}
		q := s.Queue()
		if len(q) != 3 || q[0].RecordID != recs[2].ID || q[1].RecordID != recs[0].ID || q[1].To != model.KindUnknown || q[2].RecordID != recs[1].ID {
			t.Fatalf("queue = %+v", q)
		}
		if err := s.DiscardQueue(); err != nil {
			t.Fatal(err)
		}
		if len(s.Queue()) != 0 || len(s.History()) != 0 {
			t.Fatal("discard left edits behind")
		}
		if r, _ := s.Record(recs[0].ID); r.Version != 1 {
			t.Fatalf("discarded edit changed version to %d", r.Version)
		}
	})

	t.Run("RepeatedEditsAddVersions", func(t *testing.T) {
		s, dir := fresh(t)
		if _, err := s.Import("aib.csv", Fixture(t, "aib_2026.csv"), ""); err != nil {
			t.Fatal(err)
		}
		id := s.Records()[0].ID
		for _, k := range []model.Kind{model.KindTransfer, model.KindUnknown, model.KindSpending} {
			if err := s.QueueEdit(id, k); err != nil {
				t.Fatal(err)
			}
			if _, err := s.ApplyQueue(); err != nil {
				t.Fatal(err)
			}
		}
		s = reopen(t, s, dir)
		r, _ := s.Record(id)
		if r.Version != 4 || r.Kind != model.KindSpending || r.KindBy != "user" || len(s.History()) != 3 {
			t.Fatalf("record %+v, history %d", r, len(s.History()))
		}
	})

	t.Run("SettingsRoundTrip", func(t *testing.T) {
		s, dir := fresh(t)
		set := s.Settings()
		set.MarginalRateBps = 2000
		set.PAYE = false
		set.ExitTaxRateBps = 3500
		set.DIRTAtSource["AIB"] = model.Yes
		if err := s.UpdateSettings(set); err != nil {
			t.Fatal(err)
		}
		got := s.Settings()
		got.DIRTAtSource["AIB"] = model.No // must not leak into the store
		s = reopen(t, s, dir)
		if !reflect.DeepEqual(s.Settings(), set) {
			t.Fatalf("settings = %+v, want %+v", s.Settings(), set)
		}
		set.ExitTaxRateBps = 0
		set.DIRTAtSource = nil
		if err := s.UpdateSettings(set); err != nil {
			t.Fatal(err)
		}
		s = reopen(t, s, dir)
		want := set
		want.DIRTAtSource = map[string]model.Tri{}
		if !reflect.DeepEqual(s.Settings(), want) {
			t.Fatalf("settings = %+v, want %+v", s.Settings(), want)
		}
	})

	t.Run("PersistsEverything", func(t *testing.T) {
		s, dir := fresh(t)
		Populate(t, s)
		before := Take(s)
		after := Take(reopen(t, s, dir))
		if !reflect.DeepEqual(before, after) {
			t.Fatalf("snapshot changed on reopen\nbefore %+v\nafter  %+v", before, after)
		}
	})

	t.Run("Mappings", func(t *testing.T) {
		s, dir := fresh(t)
		if s.Mappings() == nil || len(s.Mappings()) != 0 {
			t.Fatal("no mappings must be [], not nil")
		}
		a := store.Mapping{Name: "bank-a", Signature: "sig-a", Spec: json.RawMessage(`{"name":"bank-a"}`)}
		b := store.Mapping{Name: "bank-b", Signature: "sig-b", Spec: json.RawMessage(`{"name":"bank-b"}`), CreatedAt: "2026-01-01T00:00:00Z"}
		for _, m := range []store.Mapping{a, b} {
			if err := s.SaveMapping(m); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.SaveMapping(a); err == nil {
			t.Fatal("saving a name twice must fail")
		}
		if err := s.SaveMapping(store.Mapping{Name: "bad", Signature: "x", Spec: json.RawMessage(`{`)}); err == nil {
			t.Fatal("invalid JSON spec must be refused")
		}
		got := s.Mappings()
		got[0].Spec[2] = 'X' // must not reach the store
		s = reopen(t, s, dir)
		got = s.Mappings()
		if len(got) != 2 || got[0].Name != "bank-a" || got[1].Name != "bank-b" || got[0].CreatedAt == "" || got[1].CreatedAt != b.CreatedAt {
			t.Fatalf("mappings = %+v", got)
		}
		if string(got[0].Spec) != `{"name":"bank-a"}` || got[0].Signature != "sig-a" {
			t.Fatalf("mapping changed: %s %s", got[0].Spec, got[0].Signature)
		}
		if err := s.RemoveMapping("bank-a"); err != nil {
			t.Fatal(err)
		}
		if err := s.RemoveMapping("bank-a"); err == nil {
			t.Fatal("removing a missing mapping must fail")
		}
		if got := reopen(t, s, dir).Mappings(); len(got) != 1 || got[0].Name != "bank-b" {
			t.Fatalf("after remove: %+v", got)
		}
	})

	t.Run("Balances", func(t *testing.T) {
		s, dir := fresh(t)
		csv := "date,description,amount,currency,balance\n2026-01-02,Opening,100.00,EUR,100.00\n2026-01-03,Shop,-20.00,EUR,\n"
		if _, err := s.Import("bal.csv", []byte(csv), ""); err != nil {
			t.Fatal(err)
		}
		recs := reopen(t, s, dir).Records()
		if len(recs) != 2 || recs[0].Balance == nil || recs[0].Balance.Minor != 10000 || recs[0].Balance.Currency != "EUR" || recs[1].Balance != nil {
			t.Fatalf("balances = %+v / %+v", recs[0].Balance, recs[1].Balance)
		}
	})

	t.Run("SnapshotTo", func(t *testing.T) {
		s, _ := fresh(t)
		Populate(t, s)
		if _, err := s.AddInput(store.Input{Kind: "price", Body: json.RawMessage(`{"asset":"EXC"}`)}); err != nil {
			t.Fatal(err)
		}
		dst := t.TempDir()
		if err := s.SnapshotTo(dst); err != nil {
			t.Fatal(err)
		}
		if err := s.SnapshotTo(dst); err == nil {
			t.Error("a snapshot must never overwrite one already there")
		}
		c := open(t, dst)
		defer c.Close()
		if !reflect.DeepEqual(Take(s), Take(c)) {
			t.Fatal("snapshot differs from the store it was taken from")
		}
		if !reflect.DeepEqual(s.Inputs(), c.Inputs()) {
			t.Fatal("snapshot lost entered values")
		}
	})

	t.Run("Inputs", func(t *testing.T) {
		s, dir := fresh(t)
		if got := s.Inputs(); got == nil || len(got) != 0 {
			t.Fatalf("empty inputs = %#v, want []", got)
		}
		if _, err := s.AddInput(store.Input{Kind: "price", Body: json.RawMessage("not json")}); err == nil {
			t.Fatal("invalid body accepted")
		}
		a, err := s.AddInput(store.Input{Kind: "price", Body: json.RawMessage(`{"asset":"EXC"}`)})
		if err != nil || a.ID != "v1" || a.AddedAt == "" {
			t.Fatalf("add = %+v, %v", a, err)
		}
		if b, err := s.AddInput(store.Input{Kind: "reorg", Body: json.RawMessage(`{}`)}); err != nil || b.ID != "v2" {
			t.Fatalf("second add = %+v, %v", b, err)
		}
		if err := s.RemoveInput("v1"); err != nil {
			t.Fatal(err)
		}
		if err := s.RemoveInput("v1"); err == nil {
			t.Fatal("removed twice")
		}
		if err := s.RemoveInput("v9"); err == nil {
			t.Fatal("removed a missing input")
		}
		s = reopen(t, s, dir)
		got := s.Inputs()
		if len(got) != 2 || got[0].RemovedAt == "" || got[1].RemovedAt != "" || string(got[0].Body) != `{"asset":"EXC"}` || got[1].Kind != "reorg" {
			t.Fatalf("after reopen: %+v", got)
		}
		// IDs keep counting past removed inputs.
		if c, err := s.AddInput(store.Input{Kind: "price", Body: json.RawMessage(`{}`)}); err != nil || c.ID != "v3" {
			t.Fatalf("third add = %+v, %v", c, err)
		}
	})

	t.Run("CorporateActionSides", func(t *testing.T) {
		s, dir := fresh(t)
		if _, err := s.Import("split.csv", []byte(splitTemplate), ""); err != nil {
			t.Fatal(err)
		}
		tr := reopen(t, s, dir).Trades()
		if len(tr) != 3 || tr[1].Side != model.Split || tr[1].Qty != 3*model.QtyScale || tr[1].Total.Minor != 0 ||
			tr[2].Side != model.Rename || tr[2].Asset != "NEWT" || tr[2].From != "SPLT" || tr[2].Qty != 0 {
			t.Fatalf("trades = %+v", tr)
		}
	})

	t.Run("SchemeTradesPersist", func(t *testing.T) {
		s, dir := fresh(t)
		if _, err := s.Import("scheme.csv", Fixture(t, "trades_scheme_2026.csv"), ""); err != nil {
			t.Fatal(err)
		}
		tr := reopen(t, s, dir).Trades()
		if len(tr) != 4 || tr[0].Scheme != model.SchemeRSU || tr[0].Paid == nil || tr[0].Paid.Minor != 0 || tr[0].Total.Minor != 4200000 ||
			tr[2].Scheme != model.SchemeESPP || tr[2].Paid.Minor != 460000 || tr[2].Paid.Currency != "EUR" {
			t.Fatalf("trades = %+v", tr)
		}
		for _, i := range []int{1, 3} {
			if tr[i].Scheme != "" || tr[i].Paid != nil {
				t.Fatalf("sell %d = %+v", i, tr[i])
			}
		}
	})

	t.Run("OverlappingExports", func(t *testing.T) {
		s, dir := fresh(t)
		full := Fixture(t, "revolut_trading_2026.csv")
		lines := strings.SplitAfter(string(full), "\n")
		// An earlier, shorter export: header plus the first four rows.
		early := strings.Join(lines[:5], "")
		out, err := s.Import("early.csv", []byte(early), "")
		if err != nil || out.AlreadyImported != 0 {
			t.Fatalf("early export: %+v, %v", out, err)
		}
		before := len(s.Records()) + len(s.Trades())
		if before != 4 {
			t.Fatalf("early export gave %d rows", before)
		}
		out, err = s.Import("full.csv", full, "")
		if err != nil {
			t.Fatal(err)
		}
		if out.AlreadyImported != 4 {
			t.Fatalf("already imported = %d, want 4", out.AlreadyImported)
		}
		total := len(s.Records()) + len(s.Trades())
		if total != before+len(out.Result.Records)+len(out.Result.Trades) {
			t.Fatalf("rows %d, want %d", total, before+len(out.Result.Records)+len(out.Result.Trades))
		}
		seen := map[string]bool{}
		for _, r := range s.Records() {
			if r.Key == "" || seen[r.Key] {
				t.Fatalf("missing or repeated key on %+v", r)
			}
			seen[r.Key] = true
		}
		for _, tr := range s.Trades() {
			if tr.Key == "" || seen[tr.Key] {
				t.Fatalf("missing or repeated key on %+v", tr)
			}
			seen[tr.Key] = true
		}
		files := reopen(t, s, dir).Files()
		if len(files) != 2 || files[1].Records+files[1].Trades != len(out.Result.Records)+len(out.Result.Trades) {
			t.Fatalf("files = %+v", files)
		}
	})

	t.Run("SuggestedEdits", func(t *testing.T) {
		s, dir := fresh(t)
		if _, err := s.Import("aib.csv", Fixture(t, "aib_2026.csv"), ""); err != nil {
			t.Fatal(err)
		}
		recs := s.Records()
		a, b := recs[0].ID, recs[1].ID
		if ok, err := s.SuggestEdit(a, model.KindFee, "llm:m", "looks like a bank fee"); err != nil || !ok {
			t.Fatalf("suggest: %v, %v", ok, err)
		}
		// A later suggestion replaces an earlier suggestion...
		if ok, err := s.SuggestEdit(a, model.KindSpending, "llm:m2", "card payment"); err != nil || !ok {
			t.Fatalf("re-suggest: %v, %v", ok, err)
		}
		// ...but never the person's own queued change.
		if err := s.QueueEdit(b, model.KindTransfer); err != nil {
			t.Fatal(err)
		}
		if ok, err := s.SuggestEdit(b, model.KindFee, "llm:m", "fee"); err != nil || ok {
			t.Fatalf("suggestion over the person's edit: queued=%v err=%v", ok, err)
		}
		if _, err := s.SuggestEdit(a, model.KindFee, "", "x"); err == nil {
			t.Fatal("a suggestion must say who made it")
		}
		if _, err := s.SuggestEdit("missing", model.KindFee, "llm:m", "x"); err == nil {
			t.Fatal("unknown record must fail")
		}
		if _, err := s.SuggestEdit(a, model.Kind("bogus"), "llm:m", "x"); err == nil {
			t.Fatal("invalid kind must fail")
		}
		s = reopen(t, s, dir)
		q := s.Queue()
		if len(q) != 2 || q[0].RecordID != a || q[0].To != model.KindSpending || q[0].By != "llm:m2" || q[0].Reason != "card payment" ||
			q[1].RecordID != b || q[1].By != "" || q[1].To != model.KindTransfer {
			t.Fatalf("queue = %+v", q)
		}
		// The person taking over a suggestion clears its provenance.
		if err := s.QueueEdit(a, model.KindFee); err != nil {
			t.Fatal(err)
		}
		if q := s.Queue(); q[0].By != "" || q[0].Reason != "" {
			t.Fatalf("person's edit kept suggestion provenance: %+v", q[0])
		}
		if ok, _ := s.SuggestEdit(a, model.KindSpending, "llm:m", "again"); ok {
			t.Fatal("suggestion replaced the person's edit")
		}
		if err := s.DiscardQueue(); err != nil {
			t.Fatal(err)
		}
		if ok, err := s.SuggestEdit(a, model.KindFee, "llm:m", "bank charge"); err != nil || !ok {
			t.Fatal(err)
		}
		if n, err := s.ApplyQueue(); err != nil || n != 1 {
			t.Fatalf("apply = %d, %v", n, err)
		}
		r, _ := s.Record(a)
		h := reopen(t, s, dir).History()
		if r.KindBy != "user" || len(h) != 1 || h[0].By != "llm:m" || h[0].Reason != "bank charge" {
			t.Fatalf("applied suggestion: record %+v history %+v", r, h)
		}
	})

	t.Run("ModelCalls", func(t *testing.T) {
		s, dir := fresh(t)
		if s.ModelCalls() == nil || len(s.ModelCalls()) != 0 {
			t.Fatal("no calls must be [], not nil")
		}
		ok := store.ModelCall{Purpose: "suggest_mapping", Provider: "openai", Endpoint: "http://127.0.0.1:8080", Model: "m",
			PromptSHA256: "p1", ReplySHA256: "r1", FileSHA256: "f1", RowsSent: 8, Outcome: "ok"}
		failed := ok
		failed.PromptSHA256, failed.ReplySHA256, failed.Outcome, failed.At = "p2", "", "connection refused", "2026-12-01T10:00:00Z"
		for _, c := range []store.ModelCall{ok, failed} {
			if err := s.RecordModelCall(c); err != nil {
				t.Fatal(err)
			}
		}
		if err := s.RecordModelCall(store.ModelCall{Purpose: "x"}); err == nil {
			t.Fatal("a call without endpoint, prompt hash and outcome must be refused")
		}
		got := reopen(t, s, dir).ModelCalls()
		if len(got) != 2 || got[0].At == "" || got[0].RowsSent != 8 || got[1].Outcome != "connection refused" || got[1].At != failed.At {
			t.Fatalf("calls = %+v", got)
		}
		got[0].At = ""
		if want := ok; got[0] != want {
			t.Fatalf("call changed: %+v", got[0])
		}
	})

	t.Run("ConcurrentUse", func(t *testing.T) {
		s, _ := fresh(t)
		if _, err := s.Import("aib.csv", Fixture(t, "aib_2026.csv"), ""); err != nil {
			t.Fatal(err)
		}
		recs := s.Records()
		var wg sync.WaitGroup
		errs := make(chan error, len(recs))
		for _, r := range recs {
			wg.Add(1)
			go func(id string) {
				defer wg.Done()
				errs <- s.QueueEdit(id, model.KindTransfer)
				_ = s.Records()
				_ = s.Queue()
			}(r.ID)
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			if err != nil {
				t.Fatal(err)
			}
		}
		if len(s.Queue()) != len(recs) {
			t.Fatalf("queue = %d, want %d", len(s.Queue()), len(recs))
		}
	})
}

// splitTemplate is a trades-template file with a split, for store tests.
const splitTemplate = "date,asset,side,quantity,total_eur,from\n2026-01-02,SPLT,buy,1,10.00,\n2026-02-02,SPLT,split,3,,\n2026-03-02,NEWT,rename,,,splt\n"
