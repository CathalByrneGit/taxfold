// Package sqlite is the default store backend: one SQLite database per
// profile (taxfold.db) next to the content-addressed blobs/ directory.
//
// It uses modernc.org/sqlite (pure Go), so CGO_ENABLED=0 builds work. The
// database runs in WAL mode with foreign keys on and a busy timeout; one
// connection is used, so this process has a single writer.
//
// Reads are served from an in-memory copy loaded once and reloaded whenever
// another process commits (PRAGMA data_version), so the read methods of
// store.Store cannot fail mid-request. Every write is one transaction; the copy
// is reloaded after it commits.
package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/CathalByrneGit/taxfold/internal/ingest"
	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/money"
	"github.com/CathalByrneGit/taxfold/internal/store"

	_ "modernc.org/sqlite" // registers the "sqlite" database/sql driver
)

// FileName is the database file inside a profile directory.
const FileName = "taxfold.db"

// Store is a profile backed by SQLite.
type Store struct {
	dir string
	db  *sql.DB
	now func() time.Time

	mu      sync.Mutex
	version int64 // PRAGMA data_version when the copy was loaded
	c       cache
}

type cache struct {
	files    []store.File
	records  []model.Record
	byID     map[string]int
	trades   []model.Trade
	queue    []store.Edit
	history  []store.Edit
	settings model.Settings
	mappings []store.Mapping
	inputs   []store.Input
	calls    []store.ModelCall
}

var _ store.Store = (*Store)(nil)

// fileURI is the SQLite URI for an absolute, slash-separated path. A
// Windows drive path ("C:/...") gets a leading slash, giving file:///C:/...;
// without it the URI is file://C:/... and SQLite reads "C:" as a host.
func fileURI(path string, q url.Values) string {
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return (&url.URL{Scheme: "file", Path: path, RawQuery: q.Encode()}).String()
}

// Open opens or creates the profile in dir.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(store.BlobDir(dir), 0o700); err != nil {
		return nil, err
	}
	abs, err := filepath.Abs(filepath.Join(dir, FileName))
	if err != nil {
		return nil, err
	}
	q := url.Values{}
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "foreign_keys(1)")
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "synchronous(FULL)")
	q.Set("_txlock", "immediate")
	db, err := sql.Open("sqlite", fileURI(filepath.ToSlash(abs), q))
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", abs, err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(0)
	db.SetConnMaxIdleTime(0)
	s := &Store{dir: dir, db: db, now: time.Now}
	if err := s.open(); err != nil {
		db.Close()
		return nil, fmt.Errorf("open %s: %w", abs, err)
	}
	return s, nil
}

func (s *Store) open() error {
	ctx := context.Background()
	if err := migrate(ctx, s.db); err != nil {
		return err
	}
	return s.load(ctx)
}

// SnapshotTo copies the database into dir with VACUUM INTO: one consistent
// read transaction, so a running `taxfold serve` does not matter.
func (s *Store) SnapshotTo(dir string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	dst := filepath.Join(dir, FileName)
	if _, err := os.Stat(dst); err == nil {
		return fmt.Errorf("snapshot: %s already exists", dst)
	}
	if _, err := s.db.ExecContext(context.Background(), "VACUUM INTO ?", dst); err != nil {
		return fmt.Errorf("snapshot: %w", err)
	}
	return nil
}

// Close closes the database.
func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.db.Close()
}

func (s *Store) stamp() string { return s.now().UTC().Format(time.RFC3339) }

// refresh reloads the copy if another connection has committed since it was
// loaded. On error the last good copy is kept.
func (s *Store) refresh() {
	ctx := context.Background()
	var v int64
	if err := s.db.QueryRowContext(ctx, "PRAGMA data_version").Scan(&v); err != nil || v == s.version {
		return
	}
	_ = s.load(ctx)
}

// load reads the whole profile in one read transaction.
func (s *Store) load(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var c cache
	if c.files, err = loadFiles(ctx, tx); err != nil {
		return fmt.Errorf("load files: %w", err)
	}
	if c.records, err = loadRecords(ctx, tx); err != nil {
		return fmt.Errorf("load records: %w", err)
	}
	if c.trades, err = loadTrades(ctx, tx); err != nil {
		return fmt.Errorf("load trades: %w", err)
	}
	if c.queue, err = loadEdits(ctx, tx, "queue"); err != nil {
		return fmt.Errorf("load queue: %w", err)
	}
	if c.history, err = loadEdits(ctx, tx, "history"); err != nil {
		return fmt.Errorf("load history: %w", err)
	}
	if c.calls, err = loadModelCalls(ctx, tx); err != nil {
		return fmt.Errorf("load model calls: %w", err)
	}
	if c.inputs, err = loadInputs(ctx, tx); err != nil {
		return fmt.Errorf("load inputs: %w", err)
	}
	if c.mappings, err = loadMappings(ctx, tx); err != nil {
		return fmt.Errorf("load mappings: %w", err)
	}
	if c.settings, err = loadSettings(ctx, tx); err != nil {
		return fmt.Errorf("load settings: %w", err)
	}
	var v int64
	if err := tx.QueryRowContext(ctx, "PRAGMA data_version").Scan(&v); err != nil {
		return err
	}
	c.byID = make(map[string]int, len(c.records))
	for i, r := range c.records {
		c.byID[r.ID] = i
	}
	s.c, s.version = c, v
	return nil
}

// write runs fn in one immediate transaction and reloads the copy.
func (s *Store) write(fn func(ctx context.Context, tx *sql.Tx) error) error {
	ctx := context.Background()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(ctx, tx); err != nil {
		tx.Rollback()
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return s.load(ctx)
}

// Import parses and stores a file. Re-importing identical bytes changes nothing.
func (s *Store) Import(name string, raw []byte, profile string, extra ...*ingest.Profile) (*store.ImportOutcome, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	hash := ingest.Hash(raw)
	var existing string
	err := s.db.QueryRow("SELECT profile FROM files WHERE hash = ?", hash).Scan(&existing)
	if err == nil {
		return &store.ImportOutcome{Duplicate: true, Result: &ingest.Result{FileHash: hash, Profile: existing}}, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("import %s: %w", filepath.Base(name), err)
	}
	res, err := ingest.Parse(raw, profile, extra...)
	if err != nil {
		return nil, err
	}
	if err := store.WriteBlob(s.dir, hash, raw); err != nil {
		return nil, err
	}
	// Rows already imported from an overlapping export are skipped.
	s.refresh()
	known := map[string]bool{}
	for _, r := range s.c.records {
		if r.Key != "" {
			known[r.Key] = true
		}
	}
	for _, t := range s.c.trades {
		if t.Key != "" {
			known[t.Key] = true
		}
	}
	already := 0
	recs := res.Records[:0:0]
	for _, r := range res.Records {
		if r.Key != "" && known[r.Key] {
			already++
			continue
		}
		recs = append(recs, r)
	}
	trades := res.Trades[:0:0]
	for _, t := range res.Trades {
		if t.Key != "" && known[t.Key] {
			already++
			continue
		}
		trades = append(trades, t)
	}
	res.Records, res.Trades = recs, trades
	if already > 0 {
		res.Warnings = append(res.Warnings, fmt.Sprintf("%d row(s) were already imported from another file and were skipped", already))
	}
	f := store.File{
		Hash: hash, Name: filepath.Base(name), Profile: res.Profile,
		ImportedAt: s.stamp(), Records: len(res.Records), Trades: len(res.Trades),
	}
	err = s.write(func(ctx context.Context, tx *sql.Tx) error {
		return insertFile(ctx, tx, f, res.Records, res.Trades, f.ImportedAt)
	})
	if err != nil {
		return nil, fmt.Errorf("import %s: %w", f.Name, err)
	}
	return &store.ImportOutcome{Result: res, AlreadyImported: already}, nil
}

// insertFile adds a file with its records (at their current version) and trades.
func insertFile(ctx context.Context, tx *sql.Tx, f store.File, recs []model.Record, trades []model.Trade, at string) error {
	if _, err := tx.ExecContext(ctx,
		"INSERT INTO files (hash, name, profile, imported_at, records, trades) VALUES (?, ?, ?, ?, ?, ?)",
		f.Hash, f.Name, f.Profile, f.ImportedAt, f.Records, f.Trades); err != nil {
		return err
	}
	rec, err := tx.PrepareContext(ctx, `INSERT INTO records
		(id, file_hash, row, profile, institution, account, date, amount_minor, amount_currency, description, withheld_minor, withheld_currency, source_key,
		 balance_minor, balance_currency)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer rec.Close()
	ver, err := tx.PrepareContext(ctx, "INSERT INTO record_versions (record_id, version, kind, kind_by, at) VALUES (?, ?, ?, ?, ?)")
	if err != nil {
		return err
	}
	defer ver.Close()
	for _, r := range recs {
		if err := validKind(r.Kind); err != nil {
			return fmt.Errorf("record %s: %w", r.ID, err)
		}
		var balMinor any
		balCur := ""
		if r.Balance != nil {
			balMinor, balCur = r.Balance.Minor, r.Balance.Currency
		}
		if _, err := rec.ExecContext(ctx, r.ID, f.Hash, r.Row, r.Profile, r.Institution, r.Account, r.Date,
			r.Amount.Minor, r.Amount.Currency, r.Description, r.Withheld.Minor, r.Withheld.Currency, r.Key, balMinor, balCur); err != nil {
			return fmt.Errorf("record %s: %w", r.ID, err)
		}
		v := r.Version
		if v < 1 {
			v = 1
		}
		if _, err := ver.ExecContext(ctx, r.ID, v, string(r.Kind), r.KindBy, at); err != nil {
			return fmt.Errorf("record %s: %w", r.ID, err)
		}
	}
	tr, err := tx.PrepareContext(ctx, `INSERT INTO trades
		(id, file_hash, row, date, asset, side, qty, total_minor, total_currency, class, isin, source_key, from_asset, scheme, paid_minor)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer tr.Close()
	for _, t := range trades {
		if !model.ValidSide(t.Side) {
			return fmt.Errorf("trade %s: unknown side %q", t.ID, t.Side)
		}
		if t.Class != "" {
			if _, err := model.ParseClass(string(t.Class)); err != nil {
				return fmt.Errorf("trade %s: %w", t.ID, err)
			}
		}
		var paid int64
		if t.Scheme != "" {
			if _, err := model.ParseScheme(string(t.Scheme)); err != nil || t.Side != model.Buy || t.Paid == nil || t.Paid.Currency != t.Total.Currency {
				return fmt.Errorf("trade %s: a scheme acquisition must be a buy with the amount paid in its currency", t.ID)
			}
			paid = t.Paid.Minor
		}
		if _, err := tr.ExecContext(ctx, t.ID, f.Hash, t.Row, t.Date, t.Asset, string(t.Side), t.Qty,
			t.Total.Minor, t.Total.Currency, string(t.Class), t.ISIN, t.Key, t.From, string(t.Scheme), paid); err != nil {
			return fmt.Errorf("trade %s: %w", t.ID, err)
		}
	}
	return nil
}

func validKind(k model.Kind) error {
	if k == "" {
		return nil // not yet classified
	}
	_, err := model.ParseKind(string(k))
	return err
}

// Files lists imported files in import order.
func (s *Store) Files() []store.File {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	return append([]store.File{}, s.c.files...)
}

// Records returns all records sorted by date then ID.
func (s *Store) Records() []model.Record {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	return append([]model.Record{}, s.c.records...)
}

// Trades returns all trades sorted by date then ID.
func (s *Store) Trades() []model.Trade {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	return append([]model.Trade{}, s.c.trades...)
}

// Record finds one record.
func (s *Store) Record(id string) (model.Record, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	i, ok := s.c.byID[id]
	if !ok {
		return model.Record{}, false
	}
	return s.c.records[i], true
}

// ApplyRules sets Kind from a classifier for records no human has touched.
// It never overrides KindBy == "user" or "profile" (AGENTS.md #6).
func (s *Store) ApplyRules(suggest func(model.Record) (model.Kind, string)) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	type change struct {
		id      string
		version int
		kind    model.Kind
		by      string
	}
	var changes []change
	for _, r := range s.c.records {
		if r.KindBy == "user" || r.KindBy == "profile" {
			continue
		}
		k, rule := suggest(r)
		by := "rule:" + rule
		if rule == "" {
			by = ""
		}
		if k != r.Kind || by != r.KindBy {
			if err := validKind(k); err != nil {
				return 0, fmt.Errorf("rule %s on %s: %w", rule, r.ID, err)
			}
			changes = append(changes, change{r.ID, r.Version, k, by})
		}
	}
	if len(changes) == 0 {
		return 0, nil
	}
	at := s.stamp()
	err := s.write(func(ctx context.Context, tx *sql.Tx) error {
		st, err := tx.PrepareContext(ctx, `UPDATE record_versions SET kind = ?, kind_by = ?, at = ?
			WHERE record_id = ? AND version = ? AND kind_by NOT IN ('user', 'profile')`)
		if err != nil {
			return err
		}
		defer st.Close()
		for _, c := range changes {
			res, err := st.ExecContext(ctx, string(c.kind), c.by, at, c.id, c.version)
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n != 1 {
				return fmt.Errorf("record %s changed while rules ran; try again", c.id)
			}
		}
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("apply rules: %w", err)
	}
	return len(changes), nil
}

// QueueEdit adds a pending change. A later edit to the same record replaces
// the earlier one and keeps its place in the queue.
func (s *Store) QueueEdit(id string, to model.Kind) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	i, ok := s.c.byID[id]
	if !ok {
		return fmt.Errorf("no record %q", id)
	}
	if err := validKind(to); err != nil {
		return err
	}
	from := s.c.records[i].Kind
	return s.write(func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO queue (record_id, from_kind, to_kind, at) VALUES (?, ?, ?, ?)
			ON CONFLICT (record_id) DO UPDATE SET from_kind = excluded.from_kind, to_kind = excluded.to_kind, at = excluded.at,
				suggested_by = '', reason = ''`,
			id, string(from), string(to), s.stamp())
		return err
	})
}

// SuggestEdit queues a suggested change unless the person already queued one.
func (s *Store) SuggestEdit(id string, to model.Kind, by, reason string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	i, ok := s.c.byID[id]
	if !ok {
		return false, fmt.Errorf("no record %q", id)
	}
	if err := validKind(to); err != nil {
		return false, err
	}
	if by == "" {
		return false, fmt.Errorf("suggest edit: say who suggested it")
	}
	from := s.c.records[i].Kind
	queued := false
	err := s.write(func(ctx context.Context, tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `INSERT INTO queue (record_id, from_kind, to_kind, at, suggested_by, reason) VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT (record_id) DO UPDATE SET from_kind = excluded.from_kind, to_kind = excluded.to_kind, at = excluded.at,
				suggested_by = excluded.suggested_by, reason = excluded.reason
			WHERE queue.suggested_by != ''`,
			id, string(from), string(to), s.stamp(), by, reason)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		queued = n > 0
		return nil
	})
	return queued, err
}

// Queue lists pending edits in the order they were first queued.
func (s *Store) Queue() []store.Edit {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	return append([]store.Edit{}, s.c.queue...)
}

// ApplyQueue commits all pending edits: each adds a record version and a
// history entry.
func (s *Store) ApplyQueue() (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	n := 0
	err := s.write(func(ctx context.Context, tx *sql.Tx) error {
		n = 0
		edits, err := loadEdits(ctx, tx, "queue")
		if err != nil {
			return err
		}
		for _, e := range edits {
			var v int
			if err := tx.QueryRowContext(ctx, "SELECT MAX(version) FROM record_versions WHERE record_id = ?", e.RecordID).Scan(&v); err != nil {
				return fmt.Errorf("record %s: %w", e.RecordID, err)
			}
			if _, err := tx.ExecContext(ctx, "INSERT INTO record_versions (record_id, version, kind, kind_by, at) VALUES (?, ?, ?, 'user', ?)",
				e.RecordID, v+1, string(e.To), e.At); err != nil {
				return fmt.Errorf("record %s: %w", e.RecordID, err)
			}
			if _, err := tx.ExecContext(ctx, "INSERT INTO history (record_id, from_kind, to_kind, at, suggested_by, reason) VALUES (?, ?, ?, ?, ?, ?)",
				e.RecordID, string(e.From), string(e.To), e.At, e.By, e.Reason); err != nil {
				return err
			}
			n++
		}
		_, err = tx.ExecContext(ctx, "DELETE FROM queue")
		return err
	})
	if err != nil {
		return 0, fmt.Errorf("apply queue: %w", err)
	}
	return n, nil
}

// DiscardQueue drops all pending edits.
func (s *Store) DiscardQueue() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.write(func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, "DELETE FROM queue")
		return err
	})
}

// UnqueueEdit drops the pending edit for one record.
func (s *Store) UnqueueEdit(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.write(func(ctx context.Context, tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "DELETE FROM queue WHERE record_id = ?", id)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			return fmt.Errorf("no queued change for record %q", id)
		}
		return nil
	})
}

// History lists applied edits, oldest first.
func (s *Store) History() []store.Edit {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	return append([]store.Edit{}, s.c.history...)
}

// Settings returns a copy of the profile settings.
func (s *Store) Settings() model.Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	cp := s.c.settings
	cp.DIRTAtSource = make(map[string]model.Tri, len(s.c.settings.DIRTAtSource))
	for k, v := range s.c.settings.DIRTAtSource {
		cp.DIRTAtSource[k] = v
	}
	if s.c.settings.DividendWithholding != nil {
		cp.DividendWithholding = make(map[string]string, len(s.c.settings.DividendWithholding))
		for k, v := range s.c.settings.DividendWithholding {
			cp.DividendWithholding[k] = v
		}
	}
	return cp
}

// Mappings lists the person's own file formats, oldest first.
func (s *Store) Mappings() []store.Mapping {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	out := make([]store.Mapping, len(s.c.mappings))
	for i, m := range s.c.mappings {
		m.Spec = append(json.RawMessage{}, m.Spec...)
		out[i] = m
	}
	return out
}

// SaveMapping adds a format. A name already in use is an error.
func (s *Store) SaveMapping(m store.Mapping) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if m.Name == "" || m.Signature == "" || !json.Valid(m.Spec) {
		return fmt.Errorf("save mapping: name, signature and valid JSON spec are required")
	}
	if m.CreatedAt == "" {
		m.CreatedAt = s.stamp()
	}
	return s.write(func(ctx context.Context, tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM mappings WHERE name = ?", m.Name).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return fmt.Errorf("a format named %q already exists; remove it first or choose another name", m.Name)
		}
		_, err := tx.ExecContext(ctx, "INSERT INTO mappings (name, signature, spec, created_at) VALUES (?, ?, ?, ?)",
			m.Name, m.Signature, string(m.Spec), m.CreatedAt)
		return err
	})
}

// RemoveMapping deletes a format. Records it imported are kept.
func (s *Store) RemoveMapping(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.write(func(ctx context.Context, tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "DELETE FROM mappings WHERE name = ?", name)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return fmt.Errorf("no format named %q", name)
		}
		return nil
	})
}

// Inputs lists values the person typed in, oldest first.
func (s *Store) Inputs() []store.Input {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	out := make([]store.Input, len(s.c.inputs))
	for i, in := range s.c.inputs {
		in.Body = append(json.RawMessage{}, in.Body...)
		out[i] = in
	}
	return out
}

// AddInput stores a value with the next ID (v1, v2, ...).
func (s *Store) AddInput(in store.Input) (store.Input, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if in.Kind == "" || !json.Valid(in.Body) {
		return in, fmt.Errorf("add input: kind and valid JSON body are required")
	}
	in.AddedAt, in.RemovedAt = s.stamp(), ""
	err := s.write(func(ctx context.Context, tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM inputs").Scan(&n); err != nil {
			return err
		}
		in.ID = fmt.Sprintf("v%d", n+1)
		_, err := tx.ExecContext(ctx, "INSERT INTO inputs (id, kind, body, added_at) VALUES (?, ?, ?, ?)", in.ID, in.Kind, string(in.Body), in.AddedAt)
		return err
	})
	return in, err
}

// RemoveInput marks a value removed. Removing one twice is an error.
func (s *Store) RemoveInput(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	at := s.stamp()
	return s.write(func(ctx context.Context, tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "UPDATE inputs SET removed_at = ? WHERE id = ? AND removed_at = ''", at, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return fmt.Errorf("no value %q (or it was already removed)", id)
		}
		return nil
	})
}

// RecordModelCall appends evidence of a model call.
func (s *Store) RecordModelCall(c store.ModelCall) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c.At == "" {
		c.At = s.stamp()
	}
	if c.Purpose == "" || c.Endpoint == "" || c.PromptSHA256 == "" || c.Outcome == "" {
		return fmt.Errorf("record model call: purpose, endpoint, prompt hash and outcome are required")
	}
	return s.write(func(ctx context.Context, tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO model_calls
			(at, purpose, provider, endpoint, model, prompt_sha256, reply_sha256, file_sha256, rows_sent, outcome)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			c.At, c.Purpose, c.Provider, c.Endpoint, c.Model, c.PromptSHA256, c.ReplySHA256, c.FileSHA256, c.RowsSent, c.Outcome)
		return err
	})
}

// ModelCalls lists every model call, oldest first.
func (s *Store) ModelCalls() []store.ModelCall {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refresh()
	return append([]store.ModelCall{}, s.c.calls...)
}

func loadModelCalls(ctx context.Context, q querier) ([]store.ModelCall, error) {
	rows, err := q.QueryContext(ctx, `SELECT at, purpose, provider, endpoint, model, prompt_sha256, reply_sha256,
		file_sha256, rows_sent, outcome FROM model_calls ORDER BY seq`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []store.ModelCall{}
	for rows.Next() {
		var c store.ModelCall
		if err := rows.Scan(&c.At, &c.Purpose, &c.Provider, &c.Endpoint, &c.Model, &c.PromptSHA256, &c.ReplySHA256,
			&c.FileSHA256, &c.RowsSent, &c.Outcome); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func loadInputs(ctx context.Context, q querier) ([]store.Input, error) {
	rows, err := q.QueryContext(ctx, "SELECT id, kind, body, added_at, removed_at FROM inputs ORDER BY rowid")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []store.Input{}
	for rows.Next() {
		var in store.Input
		var body string
		if err := rows.Scan(&in.ID, &in.Kind, &body, &in.AddedAt, &in.RemovedAt); err != nil {
			return nil, err
		}
		in.Body = json.RawMessage(body)
		out = append(out, in)
	}
	return out, rows.Err()
}

func loadMappings(ctx context.Context, q querier) ([]store.Mapping, error) {
	rows, err := q.QueryContext(ctx, "SELECT name, signature, spec, created_at FROM mappings ORDER BY rowid")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []store.Mapping{}
	for rows.Next() {
		var m store.Mapping
		var spec string
		if err := rows.Scan(&m.Name, &m.Signature, &spec, &m.CreatedAt); err != nil {
			return nil, err
		}
		m.Spec = json.RawMessage(spec)
		out = append(out, m)
	}
	return out, rows.Err()
}

// UpdateSettings replaces the settings.
func (s *Store) UpdateSettings(set model.Settings) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.write(func(ctx context.Context, tx *sql.Tx) error {
		return saveSettings(ctx, tx, set)
	})
}

// saveSettings stores each JSON field of set as one row.
func saveSettings(ctx context.Context, tx *sql.Tx, set model.Settings) error {
	if set.DIRTAtSource == nil {
		set.DIRTAtSource = map[string]model.Tri{}
	}
	b, err := json.Marshal(set)
	if err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(b, &fields); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM settings"); err != nil {
		return err
	}
	for k, v := range fields {
		if _, err := tx.ExecContext(ctx, "INSERT INTO settings (key, value) VALUES (?, ?)", k, string(v)); err != nil {
			return fmt.Errorf("setting %s: %w", k, err)
		}
	}
	return nil
}

type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

func loadSettings(ctx context.Context, q querier) (model.Settings, error) {
	set := model.DefaultSettings()
	rows, err := q.QueryContext(ctx, "SELECT key, value FROM settings")
	if err != nil {
		return set, err
	}
	defer rows.Close()
	fields := map[string]json.RawMessage{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return set, err
		}
		fields[k] = json.RawMessage(v)
	}
	if err := rows.Err(); err != nil {
		return set, err
	}
	if len(fields) == 0 {
		return set, nil
	}
	b, err := json.Marshal(fields)
	if err != nil {
		return set, err
	}
	if err := json.Unmarshal(b, &set); err != nil {
		return set, fmt.Errorf("settings are corrupt: %w", err)
	}
	if set.DIRTAtSource == nil {
		set.DIRTAtSource = map[string]model.Tri{}
	}
	return set, nil
}

func loadFiles(ctx context.Context, q querier) ([]store.File, error) {
	rows, err := q.QueryContext(ctx, "SELECT hash, name, profile, imported_at, records, trades FROM files ORDER BY rowid")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []store.File{}
	for rows.Next() {
		var f store.File
		if err := rows.Scan(&f.Hash, &f.Name, &f.Profile, &f.ImportedAt, &f.Records, &f.Trades); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func loadRecords(ctx context.Context, q querier) ([]model.Record, error) {
	rows, err := q.QueryContext(ctx, `SELECT r.id, r.file_hash, r.row, r.profile, r.institution, r.account, r.date,
			r.amount_minor, r.amount_currency, r.description, r.withheld_minor, r.withheld_currency,
			v.kind, v.kind_by, v.version, r.source_key, r.balance_minor, r.balance_currency
		FROM records r
		JOIN record_versions v ON v.record_id = r.id
			AND v.version = (SELECT MAX(version) FROM record_versions WHERE record_id = r.id)
		ORDER BY r.date, r.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Record{}
	for rows.Next() {
		var r model.Record
		var kind, balCur string
		var bal sql.NullInt64
		if err := rows.Scan(&r.ID, &r.FileHash, &r.Row, &r.Profile, &r.Institution, &r.Account, &r.Date,
			&r.Amount.Minor, &r.Amount.Currency, &r.Description, &r.Withheld.Minor, &r.Withheld.Currency,
			&kind, &r.KindBy, &r.Version, &r.Key, &bal, &balCur); err != nil {
			return nil, err
		}
		if bal.Valid {
			b := money.New(bal.Int64, balCur)
			r.Balance = &b
		}
		r.Kind = model.Kind(kind)
		out = append(out, r)
	}
	return out, rows.Err()
}

func loadTrades(ctx context.Context, q querier) ([]model.Trade, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, file_hash, row, date, asset, side, qty, total_minor, total_currency, class, isin, source_key, from_asset, scheme, paid_minor
		FROM trades ORDER BY date, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Trade{}
	for rows.Next() {
		var t model.Trade
		var side, class, scheme string
		var total money.Amount
		var paid int64
		if err := rows.Scan(&t.ID, &t.FileHash, &t.Row, &t.Date, &t.Asset, &side, &t.Qty,
			&total.Minor, &total.Currency, &class, &t.ISIN, &t.Key, &t.From, &scheme, &paid); err != nil {
			return nil, err
		}
		t.Side, t.Class, t.Total = model.Side(side), model.AssetClass(class), total
		if scheme != "" {
			t.Scheme, t.Paid = model.Scheme(scheme), &money.Amount{Minor: paid, Currency: total.Currency}
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// loadEdits reads the queue or history table in order.
func loadEdits(ctx context.Context, q querier, table string) ([]store.Edit, error) {
	if table != "queue" && table != "history" {
		return nil, fmt.Errorf("no edit table %q", table)
	}
	rows, err := q.QueryContext(ctx, "SELECT record_id, from_kind, to_kind, at, suggested_by, reason FROM "+table+" ORDER BY seq")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []store.Edit{}
	for rows.Next() {
		var e store.Edit
		var from, to string
		if err := rows.Scan(&e.RecordID, &from, &to, &e.At, &e.By, &e.Reason); err != nil {
			return nil, err
		}
		e.From, e.To = model.Kind(from), model.Kind(to)
		out = append(out, e)
	}
	return out, rows.Err()
}

// keepFetches is how many refreshes per source stay as history.
const keepFetches = 20

// SavePrices stores a refresh in one transaction and trims old ones. Prices
// are not part of the records cache, so nothing is reloaded.
func (s *Store) SavePrices(p store.PriceSnapshot) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p.Source == "" || p.Fetched == "" {
		return fmt.Errorf("save prices: source and time are required")
	}
	missed, _ := json.Marshal(append([]string{}, p.Missed...))
	ctx := context.Background()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, "INSERT INTO price_fetches (source, fetched_at, missed) VALUES (?, ?, ?)", p.Source, p.Fetched, string(missed))
	if err != nil {
		return err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return err
	}
	ins, err := tx.PrepareContext(ctx, "INSERT INTO prices (fetch_id, asset, eur, symbol) VALUES (?, ?, ?, ?)")
	if err != nil {
		return err
	}
	defer ins.Close()
	for asset, q := range p.Prices {
		if _, err := ins.ExecContext(ctx, id, asset, q.EUR, q.Symbol); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM price_fetches WHERE source = ? AND id NOT IN
		(SELECT id FROM price_fetches WHERE source = ? ORDER BY id DESC LIMIT ?)`, p.Source, p.Source, keepFetches); err != nil {
		return err
	}
	return tx.Commit()
}

// LatestPrices returns the most recent refresh from a source.
func (s *Store) LatestPrices(source string) (store.PriceSnapshot, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := store.PriceSnapshot{Source: source, Prices: map[string]store.PriceQuote{}, Missed: []string{}}
	var id int64
	var missed string
	err := s.db.QueryRow("SELECT id, fetched_at, missed FROM price_fetches WHERE source = ? ORDER BY id DESC LIMIT 1", source).Scan(&id, &out.Fetched, &missed)
	if err != nil {
		return out, false
	}
	_ = json.Unmarshal([]byte(missed), &out.Missed)
	if out.Missed == nil {
		out.Missed = []string{}
	}
	rows, err := s.db.Query("SELECT asset, eur, symbol FROM prices WHERE fetch_id = ?", id)
	if err != nil {
		return out, false
	}
	defer rows.Close()
	for rows.Next() {
		var asset string
		var q store.PriceQuote
		if rows.Scan(&asset, &q.EUR, &q.Symbol) == nil {
			out.Prices[asset] = q
		}
	}
	return out, true
}
