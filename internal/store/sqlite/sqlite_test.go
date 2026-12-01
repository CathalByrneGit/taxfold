package sqlite

import (
	"database/sql"
	"os"
	"path/filepath"
	"reflect"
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

// TestMatchesJSON feeds both backends the same operations and compares
// everything except import timestamps.
func TestMatchesJSON(t *testing.T) {
	js, err := store.OpenJSON(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	sq := open(t, t.TempDir())
	defer sq.Close()
	storetest.Populate(t, js)
	storetest.Populate(t, sq)
	a, b := storetest.Take(js), storetest.Take(sq)
	for _, s := range []*storetest.Snapshot{&a, &b} {
		for i := range s.Files {
			s.Files[i].ImportedAt = ""
		}
		for i := range s.Queue {
			s.Queue[i].At = ""
		}
		for i := range s.History {
			s.History[i].At = ""
		}
	}
	if !reflect.DeepEqual(a, b) {
		t.Fatalf("backends differ\njson   %+v\nsqlite %+v", a, b)
	}
}

func TestMigratesJSON(t *testing.T) {
	dir := t.TempDir()
	js, err := store.OpenJSON(dir)
	if err != nil {
		t.Fatal(err)
	}
	storetest.Populate(t, js)
	want := storetest.Take(js)
	if len(want.Queue) == 0 || len(want.History) == 0 || len(want.Trades) == 0 {
		t.Fatalf("fixture snapshot too thin: %+v", want)
	}

	s := open(t, dir)
	if got := storetest.Take(s); !reflect.DeepEqual(got, want) {
		t.Fatalf("migrated data differs\nwant %+v\ngot  %+v", want, got)
	}
	if _, err := os.Stat(filepath.Join(dir, "data.json")); !os.IsNotExist(err) {
		t.Fatalf("data.json should be renamed, stat err = %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "data.json.migrated")); err != nil {
		t.Fatalf("data.json.migrated missing: %v", err)
	}
	s.Close()

	// Reopening does not migrate again, and the store keeps working.
	s = open(t, dir)
	defer s.Close()
	if got := storetest.Take(s); !reflect.DeepEqual(got, want) {
		t.Fatal("data changed on reopen")
	}
	if n, err := s.ApplyQueue(); err != nil || n != 1 {
		t.Fatalf("apply migrated queue = %d, %v", n, err)
	}

	// The kept JSON copy still opens with the reference backend.
	mig := t.TempDir()
	b, err := os.ReadFile(filepath.Join(dir, "data.json.migrated"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mig, "data.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	back, err := store.OpenJSON(mig)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(storetest.Take(back), want) {
		t.Fatal("data.json.migrated does not round-trip")
	}
}

func TestInterruptedMigrationOnlyRenames(t *testing.T) {
	dir := t.TempDir()
	js, err := store.OpenJSON(dir)
	if err != nil {
		t.Fatal(err)
	}
	storetest.Populate(t, js)
	raw, err := os.ReadFile(filepath.Join(dir, "data.json"))
	if err != nil {
		t.Fatal(err)
	}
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
	other := t.TempDir()
	js, err := store.OpenJSON(other)
	if err != nil {
		t.Fatal(err)
	}
	storetest.Populate(t, js)
	b, _ := os.ReadFile(filepath.Join(other, "data.json"))
	if err := os.WriteFile(filepath.Join(dir, "data.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir); err == nil || !strings.Contains(err.Error(), "already holds data") {
		t.Fatalf("want refusal, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "data.json")); err != nil {
		t.Fatal("data.json must be left in place when refused")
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
