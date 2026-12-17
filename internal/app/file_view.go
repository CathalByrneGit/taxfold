package app

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/CathalByrneGit/taxfold/internal/ingest"
	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/store"
)

// maxFileRows is the most rows of a file shown at once.
const maxFileRows = 2000

// FileView is one imported file: what is in it, and what taxfold read from it.
type FileView struct {
	File      store.File     `json:"file"`
	Header    []string       `json:"header"`
	Rows      [][]string     `json:"rows"` // the first maxFileRows
	TotalRows int            `json:"total_rows"`
	Note      string         `json:"note,omitempty"` // why the contents are not shown
	Records   []model.Record `json:"records"`
	Trades    []model.Trade  `json:"trades"`
}

// OpenFile shows an imported file, named by its SHA-256 or a unique start of it.
func (a *App) OpenFile(hash string) (*FileView, error) {
	var found []store.File
	for _, f := range a.S.Files() {
		if hash != "" && strings.HasPrefix(f.Hash, hash) {
			found = append(found, f)
		}
	}
	if len(found) != 1 {
		return nil, fmt.Errorf("no single imported file matches %q", hash)
	}
	v := &FileView{File: found[0], Header: []string{}, Rows: [][]string{}, Records: []model.Record{}, Trades: []model.Trade{}}
	for _, r := range a.S.Records() {
		if r.FileHash == v.File.Hash {
			v.Records = append(v.Records, r)
		}
	}
	for _, t := range a.S.Trades() {
		if t.FileHash == v.File.Hash {
			v.Trades = append(v.Trades, t)
		}
	}
	raw, err := os.ReadFile(filepath.Join(store.BlobDir(a.Dir), v.File.Hash))
	switch {
	case err != nil:
		v.Note = "The stored copy of this file could not be read."
	case bytes.HasPrefix(raw, []byte("%PDF")):
		v.Note = "This is a PDF, which taxfold cannot show as a table. What it read from it is in the other tabs."
	default:
		header, rows, err := ingest.ReadTable(raw)
		if err != nil {
			v.Note = "This file could not be shown as a table: " + err.Error()
			break
		}
		v.TotalRows = len(rows)
		if len(rows) > maxFileRows {
			rows = rows[:maxFileRows]
		}
		if header != nil {
			v.Header = header
		}
		if rows != nil {
			v.Rows = rows
		}
	}
	return v, nil
}
