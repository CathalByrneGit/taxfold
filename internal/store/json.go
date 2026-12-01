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

type data struct {
	Schema   int            `json:"schema"`
	Files    []File         `json:"files"`
	Records  []model.Record `json:"records"`
	Trades   []model.Trade  `json:"trades"`
	Queue    []Edit         `json:"queue"`
	History  []Edit         `json:"history"`
	Settings model.Settings `json:"settings"`
}

// JSON is the reference backend: a profile directory holding data.json plus
// blobs/<sha256>. It is kept so the SQLite backend can be checked against it
// and so existing data.json files can be migrated.
type JSON struct {
	dir string
	mu  sync.Mutex
	d   data
	now func() time.Time
}

var _ Store = (*JSON)(nil)

// OpenJSON loads or creates the JSON store in dir.
func OpenJSON(dir string) (*JSON, error) {
	if err := os.MkdirAll(filepath.Join(dir, "blobs"), 0o700); err != nil {
		return nil, err
	}
	s := &JSON{dir: dir, now: time.Now, d: data{Schema: schemaVersion, Settings: model.DefaultSettings()}}
	b, err := os.ReadFile(s.Path())
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &s.d); err != nil {
		return nil, fmt.Errorf("store: %s is corrupt: %w", s.Path(), err)
	}
	if s.d.Schema != schemaVersion {
		return nil, fmt.Errorf("store: schema %d not supported (want %d)", s.d.Schema, schemaVersion)
	}
	if s.d.Settings.DIRTAtSource == nil {
		s.d.Settings.DIRTAtSource = map[string]model.Tri{}
	}
	return s, nil
}

// Path is the location of data.json.
func (s *JSON) Path() string { return filepath.Join(s.dir, "data.json") }

// save writes atomically: temp file, fsync, rename.
func (s *JSON) save() error {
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
	return os.Rename(tmp.Name(), s.Path())
}

// Import parses and stores a file. Re-importing identical bytes changes nothing.
func (s *JSON) Import(name string, raw []byte, profile string) (*ImportOutcome, error) {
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
	if err := WriteBlob(s.dir, hash, raw); err != nil {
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
func (s *JSON) Files() []File {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]File{}, s.d.Files...)
}

// Records returns all records sorted by date then ID.
func (s *JSON) Records() []model.Record {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := append([]model.Record{}, s.d.Records...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Date != out[j].Date {
			return out[i].Date < out[j].Date
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// Trades returns all trades sorted by date then ID.
func (s *JSON) Trades() []model.Trade {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := append([]model.Trade{}, s.d.Trades...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Date != out[j].Date {
			return out[i].Date < out[j].Date
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// Record finds one record.
func (s *JSON) Record(id string) (model.Record, bool) {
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
func (s *JSON) ApplyRules(suggest func(model.Record) (model.Kind, string)) (int, error) {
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
func (s *JSON) QueueEdit(id string, to model.Kind) error {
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
func (s *JSON) Queue() []Edit {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Edit{}, s.d.Queue...)
}

// ApplyQueue commits all pending edits as new record versions.
func (s *JSON) ApplyQueue() (int, error) {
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
func (s *JSON) DiscardQueue() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.d.Queue = nil
	return s.save()
}

// History lists applied edits, oldest first.
func (s *JSON) History() []Edit {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Edit{}, s.d.History...)
}

// Settings returns a copy of the profile settings.
func (s *JSON) Settings() model.Settings {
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
func (s *JSON) UpdateSettings(set model.Settings) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if set.DIRTAtSource == nil {
		set.DIRTAtSource = map[string]model.Tri{}
	}
	s.d.Settings = set
	return s.save()
}

// Close releases nothing; the JSON store writes on every change.
func (s *JSON) Close() error { return nil }
