// Package ingest turns statement files into records and trades.
//
// Each bank or broker export is described by a Profile: the headers that
// identify it and a function that maps one row to a record. Profiles are
// unverified until checked against a real export (AGENTS.md #11).
package ingest

import (
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/money"
)

// Result is what one file produced.
type Result struct {
	FileHash    string         `json:"file_hash"`
	Profile     string         `json:"profile"`
	Institution string         `json:"institution"`
	Verified    bool           `json:"verified"`
	Records     []model.Record `json:"records"`
	Trades      []model.Trade  `json:"trades"`
	Skipped     int            `json:"skipped"`
	Warnings    []string       `json:"warnings"`
	// Positions are holdings a snapshot export lists (e.g. DEGIRO's
	// portfolio); they change no figures.
	Positions []Position `json:"positions,omitempty"`

	checkpoints []checkpoint
}

// Hash returns the hex SHA-256 of data. Files are identified by content.
func Hash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// Parse reads a CSV export. If profile is empty the profile is detected from
// the header row. extra adds the person's own mappings to the built-in formats.
func Parse(data []byte, profile string, extra ...*Profile) (*Result, error) {
	if IsPDF(data) {
		return parsePDF(data, profile)
	}
	header, rows, notes, err := readTable(data)
	if err != nil {
		return nil, err
	}
	var p *Profile
	if profile != "" {
		if p = Lookup(profile, extra...); p == nil {
			return nil, fmt.Errorf("unknown profile %q (see `taxfold profiles`)", profile)
		}
		if p.pdf != nil {
			return nil, fmt.Errorf("profile %s reads PDF statements, and this file is not a PDF", p.Name)
		}
		if missing := p.missing(header); len(missing) > 0 {
			return nil, fmt.Errorf("profile %s: file is missing columns %v", p.Name, missing)
		}
	} else if p = Detect(header, extra...); p == nil {
		return nil, fmt.Errorf("no format matches columns %v; use --profile, the generic template, or describe the file with a mapping (see docs/formats.md)", header)
	}

	res, err := parse(data, header, rows, p, nil)
	if res != nil {
		res.Warnings = append(notes, res.Warnings...)
	}
	return res, err
}

// RowError is a row a profile could not read.
type RowError struct {
	Row     int    `json:"row"`
	Message string `json:"message"`
}

// maxRowErrors bounds how many bad rows Try reports.
const maxRowErrors = 50

// Try reads a file with one profile, collecting bad rows instead of stopping
// at the first, so a new mapping can be checked before it is saved.
func Try(data []byte, p *Profile) (*Result, []RowError, error) {
	header, rows, notes, err := readTable(data)
	if err != nil {
		return nil, nil, err
	}
	if missing := p.missing(header); len(missing) > 0 {
		return nil, nil, fmt.Errorf("profile %s: file is missing columns %v", p.Name, missing)
	}
	errs := []RowError{}
	res, err := parse(data, header, rows, p, &errs)
	if res != nil {
		res.Warnings = append(notes, res.Warnings...)
	}
	return res, errs, err
}

// parse maps rows with p. With errs nil the first bad row is an error;
// otherwise bad rows are collected (up to maxRowErrors) and skipped.
func parse(data []byte, header []string, rows [][]string, p *Profile, errs *[]RowError) (*Result, error) {
	warnRows := map[string][]int{}
	var warnOrder []string
	hash := Hash(data)
	res := &Result{FileHash: hash, Profile: p.Name, Institution: p.Institution, Verified: p.Verified}
	idx := index(header)
	if !p.Verified {
		res.Warnings = append(res.Warnings, fmt.Sprintf("profile %q is unverified against a real export; check the imported rows", p.Name))
	}
	for _, c := range p.reads {
		if _, ok := idx[c]; !ok {
			res.Warnings = append(res.Warnings, fmt.Sprintf("column %q used by %s is not in this file; it is read as empty", c, p.Name))
		}
	}
	for i, cells := range rows {
		rowNo := i + 1
		r := row{idx: idx, cells: cells}
		id := fmt.Sprintf("%s-%d", hash[:12], rowNo)
		fail := func(err error) error {
			if errs == nil {
				return fmt.Errorf("row %d: %w", rowNo, err)
			}
			if len(*errs) < maxRowErrors {
				*errs = append(*errs, RowError{Row: rowNo, Message: err.Error()})
			}
			return nil
		}
		var out rowOut
		var err error
		switch {
		case p.Row != nil:
			out, err = p.Row(r)
		case p.Trade != nil:
			out.Trade, err = p.Trade(r)
		default:
			out.Record, err = p.Record(r)
		}
		if err != nil {
			if ferr := fail(err); ferr != nil {
				return nil, ferr
			}
			continue
		}
		if out.Warning != "" {
			if _, ok := warnRows[out.Warning]; !ok {
				warnOrder = append(warnOrder, out.Warning)
			}
			warnRows[out.Warning] = append(warnRows[out.Warning], rowNo)
		}
		if p := out.Position; p != nil {
			res.Positions = append(res.Positions, *p)
		}
		if c := out.Checkpoint; c != nil {
			c.Row = rowNo
			res.checkpoints = append(res.checkpoints, *c)
		}
		if t := out.Trade; t != nil {
			t.ID, t.FileHash, t.Row = id, hash, rowNo
			res.Trades = append(res.Trades, *t)
			continue
		}
		d := out.Record
		if d == nil {
			if out.Position == nil {
				res.Skipped++
			}
			continue
		}
		rec := model.Record{
			ID: id, FileHash: hash, Row: rowNo, Profile: p.Name, Institution: firstNonEmpty(d.Institution, p.Institution),
			Account: d.Account, Date: d.Date, Amount: d.Amount, Description: d.Description,
			Kind: model.KindUnknown, Withheld: d.Withheld, Version: 1, Key: d.Key, Balance: d.Balance,
		}
		if rec.Withheld.Currency == "" {
			rec.Withheld = money.New(0, rec.Amount.Currency)
		}
		if d.Kind != "" {
			rec.Kind, rec.KindBy = d.Kind, "profile"
		}
		res.Records = append(res.Records, rec)
	}
	if p.Post != nil {
		for _, w := range p.Post(res) {
			if _, ok := warnRows[w]; !ok {
				warnOrder = append(warnOrder, w)
			}
			warnRows[w] = append(warnRows[w], 0)
		}
	}
	// One line per distinct warning, naming its rows.
	for _, w := range warnOrder {
		rows := warnRows[w]
		if len(rows) == 1 && rows[0] == 0 {
			res.Warnings = append(res.Warnings, w) // a file-level warning from Post
			continue
		}
		label := "row"
		if len(rows) > 1 {
			label = "rows"
		}
		parts := make([]string, 0, len(rows))
		for i, n := range rows {
			if i == 10 {
				parts = append(parts, fmt.Sprintf("and %d more", len(rows)-10))
				break
			}
			parts = append(parts, strconv.Itoa(n))
		}
		res.Warnings = append(res.Warnings, fmt.Sprintf("%s %s: %s", label, strings.Join(parts, ", "), w))
	}
	return res, nil
}

// readCSV strips a BOM, sniffs the delimiter and returns a lower-cased header and the rows.
func readCSV(data []byte) ([]string, [][]string, error) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	first, _, _ := bytes.Cut(data, []byte("\n"))
	delim := ','
	best := bytes.Count(first, []byte(","))
	for _, d := range []rune{';', '\t'} {
		if n := bytes.Count(first, []byte(string(d))); n > best {
			delim, best = d, n
		}
	}
	cr := csv.NewReader(bytes.NewReader(data))
	cr.Comma = delim
	cr.FieldsPerRecord = -1
	cr.TrimLeadingSpace = true
	header, err := cr.Read()
	if err != nil {
		return nil, nil, fmt.Errorf("reading header: %w", err)
	}
	for i, h := range header {
		header[i] = strings.ToLower(strings.TrimSpace(h))
	}
	var rows [][]string
	for {
		rec, err := cr.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, nil, err
		}
		if blank(rec) {
			continue
		}
		rows = append(rows, rec)
	}
	return header, rows, nil
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func blank(rec []string) bool {
	for _, c := range rec {
		if strings.TrimSpace(c) != "" {
			return false
		}
	}
	return true
}

func index(header []string) map[string]int {
	m := make(map[string]int, len(header))
	for i, h := range header {
		m[h] = i
	}
	return m
}

// row gives profiles access to cells by (lower-case) column name.
type row struct {
	idx   map[string]int
	cells []string
}

func (r row) get(col string) string {
	i, ok := r.idx[col]
	if !ok || i >= len(r.cells) {
		return ""
	}
	return strings.TrimSpace(r.cells[i])
}
