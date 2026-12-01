package sqlite

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"time"

	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/store"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

type migration struct {
	version int
	name    string
	sql     string
}

var migrationName = regexp.MustCompile(`^(\d{4})_([a-z0-9_]+)\.sql$`)

// migrations lists the embedded schema migrations in order.
func migrations() ([]migration, error) {
	entries, err := fs.ReadDir(migrationFS, "migrations")
	if err != nil {
		return nil, err
	}
	var out []migration
	for _, e := range entries {
		m := migrationName.FindStringSubmatch(e.Name())
		if m == nil {
			return nil, fmt.Errorf("migration %s: name must be NNNN_name.sql", e.Name())
		}
		v, _ := strconv.Atoi(m[1])
		b, err := migrationFS.ReadFile("migrations/" + e.Name())
		if err != nil {
			return nil, err
		}
		out = append(out, migration{version: v, name: m[2], sql: string(b)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].version < out[j].version })
	for i, m := range out {
		if m.version != i+1 {
			return nil, fmt.Errorf("migrations must be numbered 0001 upwards without gaps; found %04d at position %d", m.version, i+1)
		}
	}
	return out, nil
}

// migrate applies pending migrations, each in its own transaction, and records
// them in schema_migrations.
func migrate(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version    INTEGER PRIMARY KEY,
		name       TEXT NOT NULL,
		applied_at TEXT NOT NULL
	)`); err != nil {
		return fmt.Errorf("schema_migrations: %w", err)
	}
	ms, err := migrations()
	if err != nil {
		return err
	}
	var current int
	if err := db.QueryRowContext(ctx, "SELECT COALESCE(MAX(version), 0) FROM schema_migrations").Scan(&current); err != nil {
		return err
	}
	if current > len(ms) {
		return fmt.Errorf("database schema %d is newer than this taxfold (knows %d); upgrade taxfold", current, len(ms))
	}
	for _, m := range ms[current:] {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, m.sql); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %04d_%s: %w", m.version, m.name, err)
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO schema_migrations (version, name, applied_at) VALUES (?, ?, ?)",
			m.version, m.name, time.Now().UTC().Format(time.RFC3339)); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("migration %04d_%s: %w", m.version, m.name, err)
		}
	}
	return nil
}

// importJSON copies a JSON-store data.json into an empty database in one
// transaction, then renames it data.json.migrated. The file's SHA-256 is
// recorded in legacy_json in the same transaction, so if the rename is
// interrupted the next open only finishes the rename.
func importJSON(ctx context.Context, db *sql.DB, dir string, now func() time.Time) error {
	path := filepath.Join(dir, "data.json")
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("migrate data.json: %w", err)
	}
	sum := sha256.Sum256(raw)
	hash := hex.EncodeToString(sum[:])

	var seen int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM legacy_json WHERE sha256 = ?", hash).Scan(&seen); err != nil {
		return err
	}
	if seen == 0 {
		var n int
		if err := db.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM files) + (SELECT COUNT(*) FROM queue)
			+ (SELECT COUNT(*) FROM history) + (SELECT COUNT(*) FROM settings)`).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return fmt.Errorf("migrate data.json: %s already holds data; move data.json aside and reopen", FileName)
		}
		js, err := store.OpenJSON(dir)
		if err != nil {
			return fmt.Errorf("migrate data.json: %w", err)
		}
		if err := copyJSON(ctx, db, js, hash, now().UTC().Format(time.RFC3339)); err != nil {
			return fmt.Errorf("migrate data.json: %w", err)
		}
	}
	dst, err := freeName(path + ".migrated")
	if err != nil {
		return err
	}
	if err := os.Rename(path, dst); err != nil {
		return fmt.Errorf("migrate data.json: copied, but could not rename it: %w", err)
	}
	return nil
}

func copyJSON(ctx context.Context, db *sql.DB, js *store.JSON, hash, at string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	recsByFile := map[string][]model.Record{}
	for _, r := range js.Records() {
		recsByFile[r.FileHash] = append(recsByFile[r.FileHash], r)
	}
	tradesByFile := map[string][]model.Trade{}
	for _, t := range js.Trades() {
		tradesByFile[t.FileHash] = append(tradesByFile[t.FileHash], t)
	}
	files := js.Files()
	known := map[string]bool{}
	for _, f := range files {
		known[f.Hash] = true
		if err := insertFile(ctx, tx, f, recsByFile[f.Hash], tradesByFile[f.Hash], f.ImportedAt); err != nil {
			return fmt.Errorf("file %s: %w", f.Name, err)
		}
	}
	for h := range recsByFile {
		if !known[h] {
			return fmt.Errorf("records refer to file %s, which is not in data.json", h)
		}
	}
	for h := range tradesByFile {
		if !known[h] {
			return fmt.Errorf("trades refer to file %s, which is not in data.json", h)
		}
	}
	for _, table := range []string{"queue", "history"} {
		edits := js.Queue()
		if table == "history" {
			edits = js.History()
		}
		for _, e := range edits {
			if _, err := tx.ExecContext(ctx, "INSERT INTO "+table+" (record_id, from_kind, to_kind, at) VALUES (?, ?, ?, ?)",
				e.RecordID, string(e.From), string(e.To), e.At); err != nil {
				return fmt.Errorf("%s edit for %s: %w", table, e.RecordID, err)
			}
		}
	}
	if err := saveSettings(ctx, tx, js.Settings()); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO legacy_json (sha256, imported_at) VALUES (?, ?)", hash, at); err != nil {
		return err
	}
	return tx.Commit()
}

// freeName returns p, or p.2, p.3 ... if p exists, so nothing is overwritten.
func freeName(p string) (string, error) {
	for i := 1; i < 1000; i++ {
		c := p
		if i > 1 {
			c = fmt.Sprintf("%s.%d", p, i)
		}
		if _, err := os.Stat(c); errors.Is(err, os.ErrNotExist) {
			return c, nil
		} else if err != nil {
			return "", err
		}
	}
	return "", fmt.Errorf("no free name for %s", p)
}
