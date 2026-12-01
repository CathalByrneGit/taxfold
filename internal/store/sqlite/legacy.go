package sqlite

import (
	"encoding/json"
	"fmt"

	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/store"
)

// legacyData is the data.json written by taxfold's original JSON store
// (schema 1). It is only read, once, to migrate a profile into SQLite.
type legacyData struct {
	Schema   int            `json:"schema"`
	Files    []store.File   `json:"files"`
	Records  []model.Record `json:"records"`
	Trades   []model.Trade  `json:"trades"`
	Queue    []store.Edit   `json:"queue"`
	History  []store.Edit   `json:"history"`
	Settings model.Settings `json:"settings"`
}

const legacySchema = 1

func decodeLegacy(raw []byte) (*legacyData, error) {
	d := legacyData{Settings: model.DefaultSettings()}
	if err := json.Unmarshal(raw, &d); err != nil {
		return nil, fmt.Errorf("data.json is corrupt: %w", err)
	}
	if d.Schema != legacySchema {
		return nil, fmt.Errorf("data.json schema %d not supported (want %d)", d.Schema, legacySchema)
	}
	if d.Settings.DIRTAtSource == nil {
		d.Settings.DIRTAtSource = map[string]model.Tri{}
	}
	return &d, nil
}
