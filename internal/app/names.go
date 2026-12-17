package app

import (
	"bytes"
	"encoding/csv"
	"os"
	"path/filepath"
	"strings"

	"github.com/CathalByrneGit/taxfold/internal/store"
)

// AssetNames maps an ISIN to the product name a DEGIRO export gave it.
// DEGIRO has no tickers, so shares and funds are keyed by ISIN; the name is
// for display only and is read from the stored files. A file that cannot be
// read gives no names. The result is never nil.
func (a *App) AssetNames() map[string]string {
	names := map[string]string{}
	for _, f := range a.S.Files() {
		if !strings.HasPrefix(f.Profile, "degiro-") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(store.BlobDir(a.Dir), f.Hash))
		if err != nil {
			continue
		}
		r := csv.NewReader(bytes.NewReader(raw))
		r.FieldsPerRecord = -1
		r.LazyQuotes = true
		rows, err := r.ReadAll()
		if err != nil || len(rows) == 0 {
			continue
		}
		name, isin := -1, -1
		for i, h := range rows[0] {
			switch strings.ToLower(strings.TrimSpace(h)) {
			case "product":
				name = i
			case "isin", "symbol/isin":
				isin = i
			}
		}
		if name < 0 || isin < 0 {
			continue
		}
		for _, row := range rows[1:] {
			if name >= len(row) || isin >= len(row) {
				continue
			}
			k, v := strings.ToUpper(strings.TrimSpace(row[isin])), strings.TrimSpace(row[name])
			if k != "" && v != "" && names[k] == "" {
				names[k] = v
			}
		}
	}
	return names
}
