// Package store defines how a profile's imported files, records, trades,
// queued edits and settings are kept. Two backends implement Store: SQLite
// (internal/store/sqlite, the default) and JSON (this package, the reference
// implementation). Both must pass internal/store/storetest.
//
// Invariants (AGENTS.md #5, #6): imported files are kept by SHA-256 and never
// modified; importing the same file twice is a no-op; user edits are queued and
// only applied on confirmation; applied edits are kept in History.
package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/CathalByrneGit/taxfold/internal/ingest"
	"github.com/CathalByrneGit/taxfold/internal/model"
)

// Store is a profile's data. Read methods never return nil slices.
type Store interface {
	// Import parses and stores a file. Re-importing identical bytes changes nothing.
	Import(name string, raw []byte, profile string) (*ImportOutcome, error)
	// Files lists imported files in import order.
	Files() []File
	// Records returns all records sorted by date then ID.
	Records() []model.Record
	// Trades returns all trades sorted by date then ID.
	Trades() []model.Trade
	// Record finds one record.
	Record(id string) (model.Record, bool)
	// ApplyRules sets Kind from a classifier for records no human has touched.
	// It never overrides KindBy == "user" or "profile" (AGENTS.md #6).
	ApplyRules(suggest func(model.Record) (model.Kind, string)) (int, error)
	// QueueEdit adds a pending change. A later edit to the same record
	// replaces the earlier one and keeps its place in the queue.
	QueueEdit(id string, to model.Kind) error
	// Queue lists pending edits in the order they were first queued.
	Queue() []Edit
	// ApplyQueue commits all pending edits as new record versions.
	ApplyQueue() (int, error)
	// DiscardQueue drops all pending edits.
	DiscardQueue() error
	// History lists applied edits, oldest first.
	History() []Edit
	// Settings returns a copy of the profile settings.
	Settings() model.Settings
	// UpdateSettings replaces the settings.
	UpdateSettings(set model.Settings) error
	// Close releases the backend.
	Close() error
}

// File is metadata about one imported file.
type File struct {
	Hash       string `json:"hash"`
	Name       string `json:"name"`
	Profile    string `json:"profile"`
	ImportedAt string `json:"imported_at"`
	Records    int    `json:"records"`
	Trades     int    `json:"trades"`
}

// Edit is a queued or applied change to a record's Kind.
type Edit struct {
	RecordID string     `json:"record_id"`
	From     model.Kind `json:"from"`
	To       model.Kind `json:"to"`
	At       string     `json:"at"`
}

// ImportOutcome reports what an import did.
type ImportOutcome struct {
	Duplicate bool           `json:"duplicate"`
	Result    *ingest.Result `json:"result"`
}

// BlobDir is where imported files are kept by SHA-256, for every backend.
func BlobDir(dir string) string { return filepath.Join(dir, "blobs") }

// WriteBlob stores raw under its hash, read-only. An existing blob is left
// untouched: blobs are content-addressed and never modified.
func WriteBlob(dir, hash string, raw []byte) error {
	if err := os.MkdirAll(BlobDir(dir), 0o700); err != nil {
		return err
	}
	p := filepath.Join(BlobDir(dir), hash)
	if _, err := os.Stat(p); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("blob %s: %w", hash, err)
	}
	tmp, err := os.CreateTemp(BlobDir(dir), "blob-*")
	if err != nil {
		return err
	}
	_, werr := tmp.Write(raw)
	if werr == nil {
		werr = tmp.Sync()
	}
	if cerr := tmp.Close(); werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Chmod(tmp.Name(), 0o400)
	}
	if werr == nil {
		werr = os.Rename(tmp.Name(), p)
	}
	if werr != nil {
		os.Remove(tmp.Name())
		return fmt.Errorf("blob %s: %w", hash, werr)
	}
	return nil
}
