// Package store keeps a profile's imported files, records, trades, queued edits
// and settings in one JSON document, written atomically.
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
	"sort"
	"sync"
	"time"

	"github.com/CathalByrneGit/taxfold/internal/ingest"
	"github.com/CathalByrneGit/taxfold/internal/model"
)

const schemaVersion = 1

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

type data struct {
	Schema   int            `json:"schema"`
	Files    []File         `json:"files"`
	Records  []model.Record `json:"records"`
	Trades   []model.Trade  `json:"trades"`
	Queue    []Edit         `json:"queue"`
	History  []Edit         `json:"history"`
	Settings model.Settings `json:"settings"`
}

// Store is a profile directory: data.json plus blobs/<sha256>.
type Store struct {
	dir string
	mu  sync.Mutex
	d   data
	now func() time.Time
}

// Open loads or creates the store in dir.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(filepath.Join(dir, "blobs"), 0o700); err != nil {
		return nil, err
	}
	s := &Store{dir: dir, now: time.Now, d: data{Schema: schemaVersion, Settings: model.DefaultSettings()}}
	b, err := os.ReadFile(s.path())
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &s.d); err != nil {
		return nil, fmt.Errorf("store: %s is corrupt: %w", s.path(), err)
	}
	if s.d.Schema != schemaVersion {
		return nil, fmt.Errorf("store: schema %d not supported (want %d)", s.d.Schema, schemaVersion)
	}
	if s.d.Settings.DIRTAtSource == nil {
		s.d.Settings.DIRTAtSource = map[string]model.Tri{}
	}
	return s, nil
}

func (s *Store) path() string { return filepath.Join(s.dir, "data.json") }

// save writes atomically: temp file, fsync, rename.
func (s *Store) save() error {
	b, err := json.MarshalIndent(s.d, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(s.dir, "data-*.json")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), s.path())
}

// ImportOutcome reports what an import did.
type ImportOutcome struct {
	Duplicate bool           `json:"duplicate"`
	Result    *ingest.Result `json:"result"`
}

// Import parses and stores a file. Re-importing identical bytes changes nothing.
func (s *Store) Import(name string, raw []byte, profile string) (*ImportOutcome, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	hash := ingest.Hash(raw)
	for _, f := range s.d.Files {
		if f.Hash == hash {
			return &ImportOutcome{Duplicate: true, Result: &ingest.Result{FileHash: hash, Profile: f.Profile}}, nil
		}
	}
	res, err := ingest.Parse(raw, profile)
	if err != nil {
		return nil, err
	}
	blob := filepath.Join(s.dir, "blobs", hash)
	if err := os.WriteFile(blob, raw, 0o400); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	s.d.Files = append(s.d.Files, File{
		Hash: hash, Name: filepath.Base(name), Profile: res.Profile,
		ImportedAt: s.now().UTC().Format(time.RFC3339), Records: len(res.Records), Trades: len(res.Trades),
	})
	s.d.Records = append(s.d.Records, res.Records...)
	s.d.Trades = append(s.d.Trades, res.Trades...)
	return &ImportOutcome{Result: res}, s.save()
}

// Files lists imported files.
func (s *Store) Files() []File {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]File(nil), s.d.Files...)
}

// Records returns all records sorted by date then ID.
func (s *Store) Records() []model.Record {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := append([]model.Record(nil), s.d.Records...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Date != out[j].Date {
			return out[i].Date < out[j].Date
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// Trades returns all trades sorted by date then ID.
func (s *Store) Trades() []model.Trade {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := append([]model.Trade(nil), s.d.Trades...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Date != out[j].Date {
			return out[i].Date < out[j].Date
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// Record finds one record.
func (s *Store) Record(id string) (model.Record, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.d.Records {
		if r.ID == id {
			return r, true
		}
	}
	return model.Record{}, false
}

// ApplyRules sets Kind from a classifier for records no human has touched.
// It never overrides KindBy == "user" or "profile" (AGENTS.md #6).
func (s *Store) ApplyRules(suggest func(model.Record) (model.Kind, string)) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := 0
	for i, r := range s.d.Records {
		if r.KindBy == "user" || r.KindBy == "profile" {
			continue
		}
		k, rule := suggest(r)
		by := "rule:" + rule
		if rule == "" {
			by = ""
		}
		if k != r.Kind || by != r.KindBy {
			s.d.Records[i].Kind, s.d.Records[i].KindBy = k, by
			changed++
		}
	}
	if changed == 0 {
		return 0, nil
	}
	return changed, s.save()
}

// QueueEdit adds a pending change. A later edit to the same record replaces the earlier one.
func (s *Store) QueueEdit(id string, to model.Kind) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var from model.Kind
	found := false
	for _, r := range s.d.Records {
		if r.ID == id {
			from, found = r.Kind, true
			break
		}
	}
	if !found {
		return fmt.Errorf("no record %q", id)
	}
	e := Edit{RecordID: id, From: from, To: to, At: s.now().UTC().Format(time.RFC3339)}
	for i, q := range s.d.Queue {
		if q.RecordID == id {
			s.d.Queue[i] = e
			return s.save()
		}
	}
	s.d.Queue = append(s.d.Queue, e)
	return s.save()
}

// Queue lists pending edits.
func (s *Store) Queue() []Edit {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Edit(nil), s.d.Queue...)
}

// ApplyQueue commits all pending edits as new record versions.
func (s *Store) ApplyQueue() (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for _, e := range s.d.Queue {
		for i, r := range s.d.Records {
			if r.ID == e.RecordID {
				s.d.Records[i].Kind = e.To
				s.d.Records[i].KindBy = "user"
				s.d.Records[i].Version++
				s.d.History = append(s.d.History, e)
				n++
			}
		}
	}
	s.d.Queue = nil
	return n, s.save()
}

// DiscardQueue drops all pending edits.
func (s *Store) DiscardQueue() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.d.Queue = nil
	return s.save()
}

// History lists applied edits, oldest first.
func (s *Store) History() []Edit {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Edit(nil), s.d.History...)
}

// Settings returns a copy of the profile settings.
func (s *Store) Settings() model.Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := s.d.Settings
	cp.DIRTAtSource = make(map[string]model.Tri, len(s.d.Settings.DIRTAtSource))
	for k, v := range s.d.Settings.DIRTAtSource {
		cp.DIRTAtSource[k] = v
	}
	return cp
}

// UpdateSettings replaces the settings.
func (s *Store) UpdateSettings(set model.Settings) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if set.DIRTAtSource == nil {
		set.DIRTAtSource = map[string]model.Tri{}
	}
	s.d.Settings = set
	return s.save()
}
