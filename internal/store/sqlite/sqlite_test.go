package sqlite

import (
	"bytes"
	"database/sql"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/store"
	"github.com/CathalByrneGit/taxfold/internal/store/storetest"
)

func open(t *testing.T, dir string) store.Store {
	t.Helper()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSQLiteConformance(t *testing.T) {
	storetest.Run(t, open)
}

// legacyProfile puts testdata/legacy_data.json (written by the original
// JSON store: 7 files, an applied edit, a pending edit, custom settings)
// into a new profile directory and returns the directory and the raw file.
func legacyProfile(t *testing.T) (string, []byte) {
	t.Helper()
	raw := storetest.Fixture(t, "legacy_data.json")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "data.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return dir, raw
}

// wantLegacy is what the migrated store must hold: the file's contents with
// records and trades in the store's date-then-ID order.
func wantLegacy(t *testing.T, raw []byte) storetest.Snapshot {
	t.Helper()
	d, err := decodeLegacy(raw)
	if err != nil {
		t.Fatal(err)
	}
	sort.SliceStable(d.Records, func(i, j int) bool {
		if d.Records[i].Date != d.Records[j].Date {
			return d.Records[i].Date < d.Records[j].Date
		}
		return d.Records[i].ID < d.Records[j].ID
	})
	sort.SliceStable(d.Trades, func(i, j int) bool {
		if d.Trades[i].Date != d.Trades[j].Date {
			return d.Trades[i].Date < d.Trades[j].Date
		}
		return d.Trades[i].ID < d.Trades[j].ID
	})
	return storetest.Snapshot{Files: d.Files, Records: d.Records, Trades: d.Trades, Queue: d.Queue, History: d.History, Settings: d.Settings}
}

func TestMigratesJSON(t *testing.T) {
	dir, raw := legacyProfile(t)
	want := wantLegacy(t, raw)
	if len(want.Files) != 7 || len(want.Records) != 17 || len(want.Trades) != 10 || len(want.Queue) != 1 || len(want.History) != 1 {
		t.Fatalf("fixture changed: %d files, %d records, %d trades, %d queued, %d applied",
			len(want.Files), len(want.Records), len(want.Trades), len(want.Queue), len(want.History))
	}

	s := open(t, dir)
	got := storetest.Take(s)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("migrated data differs\nwant %+v\ngot  %+v", want, got)
	}
	if got.Settings.MarginalRateBps != 4000 || got.Settings.ExitTaxRateBps != 3500 || got.Settings.DIRTAtSource["AIB"] != model.Yes {
		t.Fatalf("settings = %+v", got.Settings)
	}
	edited, ok := s.Record(got.History[0].RecordID)
	if !ok || edited.Version != 2 || edited.KindBy != "user" || edited.Kind != got.History[0].To {
		t.Fatalf("applied edit not carried over: %+v", edited)
	}
	if _, err := os.Stat(filepath.Join(dir, "data.json")); !os.IsNotExist(err) {
		t.Fatalf("data.json should be renamed, stat err = %v", err)
	}
	kept, err := os.ReadFile(filepath.Join(dir, "data.json.migrated"))
	if err != nil || !bytes.Equal(kept, raw) {
		t.Fatalf("data.json.migrated missing or changed: %v", err)
	}
	s.Close()

	// Reopening does not migrate again, and the store keeps working.
	s = open(t, dir)
	defer s.Close()
	if !reflect.DeepEqual(storetest.Take(s), want) {
		t.Fatal("data changed on reopen")
	}
	if n, err := s.ApplyQueue(); err != nil || n != 1 {
		t.Fatalf("apply migrated queue = %d, %v", n, err)
	}
	r, _ := s.Record(want.Queue[0].RecordID)
	if r.Version != 2 || r.Kind != want.Queue[0].To {
		t.Fatalf("migrated queue applied wrongly: %+v", r)
	}
}

func TestInterruptedMigrationOnlyRenames(t *testing.T) {
	dir, raw := legacyProfile(t)
	s := open(t, dir)
	want := storetest.Take(s)
	s.Close()
	// Simulate a crash between commit and rename: data.json is back.
	if err := os.WriteFile(filepath.Join(dir, "data.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	s = open(t, dir)
	defer s.Close()
	if got := storetest.Take(s); !reflect.DeepEqual(got, want) {
		t.Fatal("re-running the migration changed the data")
	}
	if _, err := os.Stat(filepath.Join(dir, "data.json.migrated.2")); err != nil {
		t.Fatalf("second copy should be kept as data.json.migrated.2: %v", err)
	}
}

func TestRefusesJSONOverExistingData(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	if _, err := s.Import("aib.csv", storetest.Fixture(t, "aib_2026.csv"), ""); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if err := os.WriteFile(filepath.Join(dir, "data.json"), storetest.Fixture(t, "legacy_data.json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir); err == nil || !strings.Contains(err.Error(), "already holds data") {
		t.Fatalf("want refusal, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "data.json")); err != nil {
		t.Fatal("data.json must be left in place when refused")
	}
}

func TestRefusesBadJSON(t *testing.T) {
	for name, body := range map[string]string{
		"corrupt":     "{not json",
		"wrongschema": `{"schema": 2}`,
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "data.json"), []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := Open(dir); err == nil {
				t.Fatal("opened a profile with a bad data.json")
			}
			if _, err := os.Stat(filepath.Join(dir, "data.json")); err != nil {
				t.Fatal("bad data.json must be left in place")
			}
		})
	}
}

func TestSchemaAndPragmas(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	var mode string
	var fk int
	if err := s.db.QueryRow("PRAGMA journal_mode").Scan(&mode); err != nil || mode != "wal" {
		t.Fatalf("journal_mode = %q, %v", mode, err)
	}
	if err := s.db.QueryRow("PRAGMA foreign_keys").Scan(&fk); err != nil || fk != 1 {
		t.Fatalf("foreign_keys = %d, %v", fk, err)
	}
	ms, err := migrations()
	if err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM schema_migrations").Scan(&n); err != nil || n != len(ms) {
		t.Fatalf("schema_migrations rows = %d (want %d), %v", n, len(ms), err)
	}
	// Foreign keys hold: a version for a missing record is refused.
	if _, err := s.db.Exec("INSERT INTO record_versions (record_id, version, kind, kind_by, at) VALUES ('nope', 1, 'unknown', '', '')"); err == nil {
		t.Fatal("foreign key not enforced")
	}
}

func TestRefusesNewerSchema(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir)
	s.Close()
	db, err := sql.Open("sqlite", filepath.Join(dir, FileName))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO schema_migrations (version, name, applied_at) VALUES (999, 'future', '')"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if _, err := Open(dir); err == nil || !strings.Contains(err.Error(), "newer") {
		t.Fatalf("want newer-schema error, got %v", err)
	}
}

// TestSeesOtherProcessWrites checks that a second handle (as when the CLI
// runs while `taxfold serve` is up) is visible without reopening.
func TestSeesOtherProcessWrites(t *testing.T) {
	dir := t.TempDir()
	a := open(t, dir)
	defer a.Close()
	b := open(t, dir)
	defer b.Close()
	if len(a.Records()) != 0 {
		t.Fatal("not empty")
	}
	if _, err := b.Import("aib.csv", storetest.Fixture(t, "aib_2026.csv"), ""); err != nil {
		t.Fatal(err)
	}
	if len(a.Records()) == 0 {
		t.Fatal("first handle did not see the second handle's import")
	}
	set := a.Settings()
	set.MarginalRateBps = 4000
	if err := a.UpdateSettings(set); err != nil {
		t.Fatal(err)
	}
	if b.Settings().MarginalRateBps != 4000 {
		t.Fatal("second handle did not see settings change")
	}
}

func TestRejectsInvalidKind(t *testing.T) {
	s := open(t, t.TempDir())
	defer s.Close()
	if _, err := s.Import("aib.csv", storetest.Fixture(t, "aib_2026.csv"), ""); err != nil {
		t.Fatal(err)
	}
	id := s.Records()[0].ID
	if err := s.QueueEdit(id, model.Kind("bogus")); err == nil {
		t.Fatal("queued an invalid kind")
	}
}
