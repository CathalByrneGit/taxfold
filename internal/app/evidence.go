package app

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/CathalByrneGit/taxfold/internal/juris/ie"
	"github.com/CathalByrneGit/taxfold/internal/report"
	"github.com/CathalByrneGit/taxfold/internal/store"
)

// EvidenceEntry is one file in an evidence pack.
type EvidenceEntry struct {
	Path   string `json:"path"`
	Bytes  int    `json:"bytes"`
	SHA256 string `json:"sha256"`
}

// EvidencePack describes the zip EvidencePack wrote.
type EvidencePack struct {
	Year    int             `json:"year"`
	Entries []EvidenceEntry `json:"entries"`
	Missing []string        `json:"missing"` // source files whose blob is gone
	Notice  string          `json:"notice"`
}

// evidenceTime stamps every zip entry, so the same profile gives the same zip.
var evidenceTime = time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC)

// EvidencePack writes one tax year's evidence as a zip to w: the report, the
// chain behind every figure (as `taxfold explain`), the imported files
// unchanged by SHA-256, applied and queued changes, entered values, checks
// and model calls, with a SHA256SUMS file. It is for the person to hand to an
// accountant or keep for a Revenue query; taxfold sends it nowhere.
func (a *App) EvidencePack(year int, w io.Writer) (*EvidencePack, error) {
	res, err := a.Report(year)
	if err != nil {
		return nil, err
	}
	pack := &EvidencePack{Year: year, Entries: []EvidenceEntry{}, Missing: []string{}, Notice: ie.Notice}
	zw := zip.NewWriter(w)
	add := func(path string, data []byte) error {
		h, err := zw.CreateHeader(&zip.FileHeader{Name: path, Method: zip.Deflate, Modified: evidenceTime})
		if err != nil {
			return err
		}
		if _, err := h.Write(data); err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		pack.Entries = append(pack.Entries, EvidenceEntry{Path: path, Bytes: len(data), SHA256: hex.EncodeToString(sum[:])})
		return nil
	}
	addJSON := func(path string, v any) error {
		b, err := json.MarshalIndent(v, "", "  ")
		if err != nil {
			return fmt.Errorf("evidence %s: %w", path, err)
		}
		return add(path, append(b, '\n'))
	}

	var md bytes.Buffer
	if err := report.Markdown(&md, res); err != nil {
		return nil, err
	}
	readme := fmt.Sprintf(`taxfold evidence pack, tax year %d

%s

Made by taxfold %s from the files listed in files.json. Nothing in it was
sent anywhere by taxfold.

  report.md, report.json   the year's checklist, figures and decisions
  figures/<id>.json        every figure with the records, trades, rules and
                           files behind it (as `+"`taxfold explain <id>`"+`)
  sources/<sha256>         each imported file, unchanged; its name is in
                           files.json, and its SHA-256 is its file name
  history.json             classification changes the person applied
  queue.json               changes queued but not applied (not in the figures)
  values.json              values entered by hand (prices, mergers, savings, rates, reliefs)
  reliefs.json             credits and reliefs claimed for the year
  receipts/<sha256>        each receipt kept for those claims; names in reliefs.json
  checks.json              completeness checks for the year
  model-calls.json         any calls to a model: when, where, prompt SHA-256
  SHA256SUMS               a checksum for every file above
`, year, ie.Notice, a.Version)
	steps := []func() error{
		func() error { return add("README.txt", []byte(readme)) },
		func() error { return add("report.md", md.Bytes()) },
		func() error { return addJSON("report.json", res) },
	}
	for _, f := range res.Figures {
		id := f.ID
		steps = append(steps, func() error {
			e, err := a.Explain(year, id)
			if err != nil {
				return err
			}
			return addJSON("figures/"+id+".json", e)
		})
	}
	files := a.S.Files()
	sort.Slice(files, func(i, j int) bool { return files[i].Hash < files[j].Hash })
	steps = append(steps,
		func() error { return addJSON("files.json", files) },
		func() error { return addJSON("history.json", nonNil(a.S.History())) },
		func() error { return addJSON("queue.json", nonNil(a.S.Queue())) },
		func() error { return addJSON("values.json", a.Values()) },
		func() error { return addJSON("checks.json", a.Checks(year)) },
		func() error { return addJSON("model-calls.json", nonNil(a.S.ModelCalls())) },
		func() error {
			rv, err := a.Reliefs(year)
			if err != nil {
				return err
			}
			return addJSON("reliefs.json", rv)
		},
	)
	receipts := a.receiptFiles(year)
	hashes := make([]string, 0, len(receipts))
	for h := range receipts {
		hashes = append(hashes, h)
	}
	sort.Strings(hashes)
	for _, h := range hashes {
		steps = append(steps, func() error {
			raw, err := a.readReceipt(h)
			if os.IsNotExist(err) {
				pack.Missing = append(pack.Missing, receipts[h])
				return nil
			}
			if err != nil {
				return fmt.Errorf("evidence: read receipt %s: %w", receipts[h], err)
			}
			return add("receipts/"+h, raw)
		})
	}
	for _, f := range files {
		steps = append(steps, func() error {
			raw, err := os.ReadFile(filepath.Join(store.BlobDir(a.Dir), f.Hash))
			if os.IsNotExist(err) {
				pack.Missing = append(pack.Missing, f.Name)
				return nil
			}
			if err != nil {
				return fmt.Errorf("evidence: read %s: %w", f.Name, err)
			}
			return add("sources/"+f.Hash, raw)
		})
	}
	for _, step := range steps {
		if err := step(); err != nil {
			zw.Close()
			return nil, err
		}
	}
	var sums strings.Builder
	for _, e := range pack.Entries {
		fmt.Fprintf(&sums, "%s  %s\n", e.SHA256, e.Path)
	}
	if err := add("SHA256SUMS", []byte(sums.String())); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return pack, nil
}

// nonNil keeps lists as [] in JSON (AGENTS.md #9).
func nonNil[T any](xs []T) []T {
	if xs == nil {
		return []T{}
	}
	return xs
}
