package app

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"time"

	"github.com/CathalByrneGit/taxfold/internal/ingest"
	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/store"
)

// previewRows is how many records a mapping test shows.
const previewRows = 10

// earliestDate is the oldest date a mapping test accepts without comment. A
// date before it usually means day and month, or the year, were misread.
const earliestDate = "1990-01-01"

// MappingTest is what trying a mapping on a sample file showed. OK means it
// can be saved: every row read, at least one record, and no problems.
type MappingTest struct {
	OK        bool              `json:"ok"`
	Mapping   string            `json:"mapping"`
	File      string            `json:"file"`
	Signature string            `json:"signature"`
	Rows      int               `json:"rows"`
	Records   int               `json:"records"`
	Skipped   int               `json:"skipped"`
	RowErrors []ingest.RowError `json:"row_errors"`
	Problems  []string          `json:"problems"`
	Warnings  []string          `json:"warnings"`
	Preview   []model.Record    `json:"preview"`
	Spec      json.RawMessage   `json:"spec,omitempty"` // the mapping as taxfold understood it
}

// TestMapping parses spec and reads the sample file with it, without storing
// anything. A spec that does not parse is an error; a file it cannot read
// fully is a test result with OK false, so the person can see why.
func (a *App) TestMapping(spec []byte, name string, raw []byte) (*MappingTest, error) {
	m, err := ingest.ParseMapping(spec)
	if err != nil {
		return nil, err
	}
	norm, _ := json.MarshalIndent(m, "", "  ")
	t := &MappingTest{Mapping: m.Name, File: filepath.Base(name), RowErrors: []ingest.RowError{}, Problems: []string{},
		Warnings: []string{}, Preview: []model.Record{}, Spec: norm}
	header, err := ingest.Header(raw)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", t.File, err)
	}
	t.Signature = ingest.Signature(header)
	res, rowErrs, err := ingest.Try(raw, m.Profile())
	if err != nil {
		t.Problems = append(t.Problems, err.Error())
		return t, nil
	}
	t.RowErrors, t.Records, t.Skipped = rowErrs, len(res.Records), res.Skipped
	t.Rows = t.Records + t.Skipped + len(rowErrs)
	t.Warnings = append(t.Warnings, res.Warnings...)
	t.Preview = append(t.Preview, res.Records[:min(previewRows, len(res.Records))]...)
	if len(rowErrs) > 0 {
		t.Problems = append(t.Problems, fmt.Sprintf("%d row(s) could not be read; fix the mapping so every row reads", len(rowErrs)))
	}
	if t.Records == 0 {
		t.Problems = append(t.Problems, "no records: check keep_if and the column names")
	}
	latest := a.now().AddDate(1, 0, 0).Format(model.DateLayout)
	var early, late, zero int
	for _, r := range res.Records {
		switch {
		case r.Date < earliestDate:
			early++
		case r.Date > latest:
			late++
		}
		if r.Amount.Minor == 0 {
			zero++
		}
	}
	if early > 0 || late > 0 {
		t.Problems = append(t.Problems, fmt.Sprintf("%d date(s) before %s or more than a year ahead: check the date format (day and month may be swapped)", early+late, earliestDate))
	}
	if zero > 0 && zero == t.Records {
		t.Problems = append(t.Problems, "every amount is zero: check the amount columns")
	}
	t.OK = len(t.Problems) == 0
	return t, nil
}

// SaveMapping tests spec on the sample file and, only if the test passes,
// saves it against that file's header signature. Future files with the same
// columns are read with it.
func (a *App) SaveMapping(spec []byte, name string, raw []byte) (*MappingTest, error) {
	t, err := a.TestMapping(spec, name, raw)
	if err != nil {
		return nil, err
	}
	if !t.OK {
		return t, fmt.Errorf("mapping %s did not pass on %s, so it was not saved", t.Mapping, t.File)
	}
	err = a.S.SaveMapping(store.Mapping{Name: t.Mapping, Signature: t.Signature, Spec: t.Spec,
		CreatedAt: a.now().UTC().Format(time.RFC3339)})
	if err != nil {
		return t, err
	}
	return t, nil
}

// MappingInfo is a saved format as listed to people and agents.
type MappingInfo struct {
	store.Mapping
	Institution string `json:"institution"`
	Problem     string `json:"problem,omitempty"` // set if the saved spec no longer parses
}

// Mappings lists the person's saved formats.
func (a *App) Mappings() []MappingInfo {
	out := []MappingInfo{}
	for _, sm := range a.S.Mappings() {
		info := MappingInfo{Mapping: sm}
		if m, err := ingest.ParseMapping(sm.Spec); err != nil {
			info.Problem = err.Error()
		} else {
			info.Institution = m.Institution
		}
		out = append(out, info)
	}
	return out
}

// RemoveMapping deletes a saved format. Records it imported stay.
func (a *App) RemoveMapping(name string) error { return a.S.RemoveMapping(name) }

// customProfiles compiles the saved formats. One that no longer parses is
// left out and shown with its problem by Mappings.
func (a *App) customProfiles() []*ingest.Profile {
	var out []*ingest.Profile
	for _, sm := range a.S.Mappings() {
		m, err := ingest.ParseMapping(sm.Spec)
		if err != nil {
			continue
		}
		p := m.Profile()
		p.Signature = sm.Signature
		out = append(out, p)
	}
	return out
}

// Profiles lists every format taxfold can read: built-in ones, then the
// person's own.
func (a *App) Profiles() []*ingest.Profile {
	return append(ingest.Profiles(), a.customProfiles()...)
}
