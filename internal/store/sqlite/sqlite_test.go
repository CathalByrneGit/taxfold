package sqlite

import (
	"database/sql"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/store"
	"github.com/CathalByrneGit/taxfold/internal/store/storetest"
)

func open(t *testing.T, dir string) store.Store {
	t.Helper()
	keepAlive(t, dir)
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSQLiteConformance(t *testing.T) {
	storetest.Run(t, open)
}

func TestSchemaAndPragmas(t *testing.T) {
	needsFile(t, "checks write-ahead logging, which needs a database file")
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
	needsFile(t, "edits the database file with a second driver")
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

// TestUpgradesOlderSchema simulates a database made before 0002: reopening
// applies the missing migration and keeps existing data.
func TestUpgradesOlderSchema(t *testing.T) {
	needsFile(t, "edits the database file with a second driver")
	dir := t.TempDir()
	s := open(t, dir)
	if _, err := s.Import("aib.csv", storetest.Fixture(t, "aib_2026.csv"), ""); err != nil {
		t.Fatal(err)
	}
	s.Close()
	db, err := sql.Open("sqlite", filepath.Join(dir, FileName))
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"DROP TABLE mappings", "DELETE FROM schema_migrations WHERE version = 2"} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	s = open(t, dir)
	defer s.Close()
	if len(s.Records()) == 0 {
		t.Fatal("data lost in upgrade")
	}
	if err := s.SaveMapping(store.Mapping{Name: "x", Signature: "s", Spec: []byte(`{}`)}); err != nil {
		t.Fatalf("mappings table missing after upgrade: %v", err)
	}
}

func TestFileURI(t *testing.T) {
	q := url.Values{"_txlock": {"immediate"}}
	for path, want := range map[string]string{
		"/home/user/.taxfold/default/taxfold.db": "file:///home/user/.taxfold/default/taxfold.db?_txlock=immediate",
		// A Windows drive path (after filepath.ToSlash): the drive belongs
		// in the path, not the authority, or SQLite reads "C:" as a host.
		"C:/Users/runner/AppData/Local/Temp/p/taxfold.db": "file:///C:/Users/runner/AppData/Local/Temp/p/taxfold.db?_txlock=immediate",
		"/home/user/My Taxes/taxfold.db":                  "file:///home/user/My%20Taxes/taxfold.db?_txlock=immediate",
	} {
		if got := fileURI(path, q); got != want {
			t.Errorf("fileURI(%q) = %q, want %q", path, got, want)
		}
	}
}
