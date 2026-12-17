// Package store defines how a profile's imported files, records, trades,
// queued edits and settings are kept. The backend is SQLite
// (internal/store/sqlite); any backend must pass internal/store/storetest.
//
// Invariants (AGENTS.md #5, #6): imported files are kept by SHA-256 and never
// modified; importing the same file twice is a no-op; user edits are queued and
// only applied on confirmation; applied edits are kept in History.
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/CathalByrneGit/taxfold/internal/ingest"
	"github.com/CathalByrneGit/taxfold/internal/model"
)

// Store is a profile's data. Read methods never return nil slices.
type Store interface {
	// Import parses and stores a file. Re-importing identical bytes changes
	// nothing. extra adds the person's own formats to the built-in ones.
	Import(name string, raw []byte, profile string, extra ...*ingest.Profile) (*ImportOutcome, error)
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
	// SuggestEdit queues a change someone other than the person proposed
	// (by, e.g. "llm:<model>", with a reason). It never replaces a change the
	// person queued themselves; it reports whether it was queued.
	SuggestEdit(id string, to model.Kind, by, reason string) (bool, error)
	// Queue lists pending edits in the order they were first queued.
	Queue() []Edit
	// ApplyQueue commits all pending edits as new record versions.
	ApplyQueue() (int, error)
	// DiscardQueue drops all pending edits.
	DiscardQueue() error
	// UnqueueEdit drops the pending edit for one record (an error if none is
	// queued). The record keeps its current kind.
	UnqueueEdit(id string) error
	// History lists applied edits, oldest first.
	History() []Edit
	// Settings returns a copy of the profile settings.
	Settings() model.Settings
	// UpdateSettings replaces the settings.
	UpdateSettings(set model.Settings) error
	// Mappings lists the person's own file formats, oldest first.
	Mappings() []Mapping
	// SaveMapping adds a format. A name already in use is an error.
	SaveMapping(m Mapping) error
	// RemoveMapping deletes a format. Records it imported are kept.
	RemoveMapping(name string) error
	// Inputs lists values the person typed in, oldest first, removed ones
	// included (with RemovedAt set).
	Inputs() []Input
	// AddInput stores a value and returns it with its ID and AddedAt.
	AddInput(in Input) (Input, error)
	// RemoveInput marks a value removed; it stays on file.
	RemoveInput(id string) error
	// SavePrices stores one refresh of online prices. The latest per source
	// is what LatestPrices returns; a few older ones are kept as history.
	SavePrices(PriceSnapshot) error
	// LatestPrices returns the most recent refresh from a source, if any.
	LatestPrices(source string) (PriceSnapshot, bool)
	// RecordModelCall appends evidence of a model call (AGENTS.md #8).
	RecordModelCall(c ModelCall) error
	// ModelCalls lists every model call, oldest first.
	ModelCalls() []ModelCall
	// SnapshotTo writes a consistent copy of the database into the empty
	// profile directory dir, even while other processes use this one.
	// Opening the backend at dir, with the blobs copied there, gives the
	// same store (backups).
	SnapshotTo(dir string) error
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
	By       string     `json:"suggested_by,omitempty"` // empty: the person; "llm:<model>": a model
	Reason   string     `json:"reason,omitempty"`
}

// Input is a value the person typed in that no file holds. Kind names the
// shape of Body ("price", "reorg"); internal/app decodes and checks it.
type Input struct {
	ID        string          `json:"id"`
	Kind      string          `json:"kind"`
	Body      json.RawMessage `json:"body"`
	AddedAt   string          `json:"added_at"`
	RemovedAt string          `json:"removed_at,omitempty"`
}

// Mapping is a saved file format. Spec is the ingest.Mapping JSON; the store
// keeps it as given and does not interpret it.
type Mapping struct {
	Name      string          `json:"name"`
	Signature string          `json:"signature"` // header signature of the file it was checked on
	Spec      json.RawMessage `json:"spec"`
	CreatedAt string          `json:"created_at"`
}

// Price sources.
const (
	SourceKraken = "kraken"
	SourceYahoo  = "yahoo"
)

// PriceQuote is one asset's price in euro per unit, as text, never a float.
type PriceQuote struct {
	EUR    string `json:"eur"`
	Symbol string `json:"symbol,omitempty"`
}

// PriceSnapshot is one refresh of online prices from a source.
type PriceSnapshot struct {
	Source  string
	Fetched string // RFC 3339
	Prices  map[string]PriceQuote
	Missed  []string // held assets the refresh found no price for
}

// ModelCall is evidence that taxfold sent something to a model.
type ModelCall struct {
	At           string `json:"at"`
	Purpose      string `json:"purpose"` // e.g. "suggest_mapping"
	Provider     string `json:"provider"`
	Endpoint     string `json:"endpoint"`
	Model        string `json:"model"`
	PromptSHA256 string `json:"prompt_sha256"`
	ReplySHA256  string `json:"reply_sha256"` // empty if no reply
	FileSHA256   string `json:"file_sha256"`  // the file the rows came from
	RowsSent     int    `json:"rows_sent"`
	Outcome      string `json:"outcome"` // "ok" or the error
}

// ImportOutcome reports what an import did.
type ImportOutcome struct {
	Duplicate bool           `json:"duplicate"`
	Result    *ingest.Result `json:"result"`
	// AlreadyImported counts rows skipped because an earlier, overlapping
	// export already supplied them (same source key).
	AlreadyImported int `json:"already_imported"`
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
