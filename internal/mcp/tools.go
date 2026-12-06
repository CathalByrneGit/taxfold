package mcp

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/CathalByrneGit/taxfold/internal/app"
	"github.com/CathalByrneGit/taxfold/internal/juris/ie"
	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/report"
)

// maxImport bounds a file an agent can import in one call.
const maxImport = 50 << 20

// Paging defaults for list_records.
const (
	defaultLimit = 200
	maxLimit     = 2000
)

type tool struct {
	Name        string
	Title       string
	Description string
	Input       map[string]any
	ReadOnly    bool
	Idempotent  bool
	run         func(args json.RawMessage) (any, error)
}

func (t tool) annotations() map[string]any {
	return map[string]any{
		"title":           t.Title,
		"readOnlyHint":    t.ReadOnly,
		"destructiveHint": false,
		"idempotentHint":  t.Idempotent,
		"openWorldHint":   false,
	}
}

// object builds a JSON Schema for an arguments object.
func object(props map[string]any, required ...string) map[string]any {
	if props == nil {
		props = map[string]any{}
	}
	s := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

var yearProp = map[string]any{
	"type":        "integer",
	"description": "Tax year, e.g. 2026. Default: the latest year with data.",
}

func kindNames() []string {
	out := make([]string, len(model.Kinds))
	for i, k := range model.Kinds {
		out[i] = string(k)
	}
	return out
}

// decode reads tool arguments strictly: unknown fields are an error.
func decode(args json.RawMessage, v any) error {
	dec := json.NewDecoder(bytes.NewReader(args))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return invalidParams("arguments: %v", err)
	}
	return nil
}

func (s *Server) year(y int) int {
	if y == 0 {
		return s.a.Years()[0]
	}
	return y
}

func (s *Server) toolList() []tool {
	return []tool{
		{
			Name:        "list_years",
			Title:       "Tax years with data",
			Description: "List the tax years that have imported data and that taxfold has rules for, newest first, plus every supported year.",
			Input:       object(nil),
			ReadOnly:    true, Idempotent: true,
			run: func(args json.RawMessage) (any, error) {
				if err := decode(args, &struct{}{}); err != nil {
					return nil, err
				}
				return map[string]any{"with_data": s.a.Years(), "supported": ie.Years()}, nil
			},
		},
		{
			Name:  "get_report",
			Title: "Tax year report",
			Description: "Compute a tax year: tasks (what to file and pay, with deadlines), figures (each with source record IDs and rule IDs), " +
				"flags that need the person's decision, CGT and fund disposals, and the rules used with their sources. Same schema as `taxfold report --json`.",
			Input:    object(map[string]any{"year": yearProp}),
			ReadOnly: true, Idempotent: true,
			run: func(args json.RawMessage) (any, error) {
				var a struct {
					Year int `json:"year"`
				}
				if err := decode(args, &a); err != nil {
					return nil, err
				}
				res, err := s.a.Report(s.year(a.Year))
				if err != nil {
					return nil, err
				}
				var buf bytes.Buffer
				if err := report.JSON(&buf, res); err != nil {
					return nil, err
				}
				return json.RawMessage(bytes.TrimSpace(buf.Bytes())), nil
			},
		},
		{
			Name:        "explain_figure",
			Title:       "Explain a figure",
			Description: "Show the full evidence chain behind one figure from get_report: the figure, its source records and trades, the files they came from and the tax rules applied (with source URLs).",
			Input: object(map[string]any{
				"figure_id": map[string]any{"type": "string", "description": "A figure ID from get_report, e.g. cgt.gains."},
				"year":      yearProp,
			}, "figure_id"),
			ReadOnly: true, Idempotent: true,
			run: func(args json.RawMessage) (any, error) {
				var a struct {
					FigureID string `json:"figure_id"`
					Year     int    `json:"year"`
				}
				if err := decode(args, &a); err != nil {
					return nil, err
				}
				if a.FigureID == "" {
					return nil, invalidParams("figure_id is required")
				}
				ex, err := s.a.Explain(s.year(a.Year), a.FigureID)
				if err != nil {
					return nil, err
				}
				return map[string]any{"explanation": ex, "notice": ie.Notice}, nil
			},
		},
		{
			Name:  "list_records",
			Title: "Records in a year",
			Description: "List a tax year's cash records (date, institution, amount, description, kind and who set it), sorted by date. " +
				"Filter by kind, e.g. kind=unknown for rows nobody has classified. Results are paged: use offset and limit; total is the full count.",
			Input: object(map[string]any{
				"year":   yearProp,
				"kind":   map[string]any{"type": "string", "enum": kindNames(), "description": "Only records of this kind."},
				"offset": map[string]any{"type": "integer", "minimum": 0, "description": "Records to skip. Default 0."},
				"limit":  map[string]any{"type": "integer", "minimum": 1, "maximum": maxLimit, "description": fmt.Sprintf("Records to return. Default %d.", defaultLimit)},
			}),
			ReadOnly: true, Idempotent: true,
			run: func(args json.RawMessage) (any, error) {
				var a struct {
					Year   int    `json:"year"`
					Kind   string `json:"kind"`
					Offset int    `json:"offset"`
					Limit  int    `json:"limit"`
				}
				if err := decode(args, &a); err != nil {
					return nil, err
				}
				if a.Kind != "" {
					if _, err := model.ParseKind(a.Kind); err != nil {
						return nil, invalidParams("%v", err)
					}
				}
				if a.Offset < 0 || a.Limit < 0 || a.Limit > maxLimit {
					return nil, invalidParams("offset must be >= 0 and limit between 1 and %d", maxLimit)
				}
				if a.Limit == 0 {
					a.Limit = defaultLimit
				}
				y := s.year(a.Year)
				all := s.a.RecordsIn(y, model.Kind(a.Kind))
				page := []model.Record{}
				if a.Offset < len(all) {
					page = all[a.Offset:min(len(all), a.Offset+a.Limit)]
				}
				return map[string]any{"year": y, "total": len(all), "offset": a.Offset, "records": page}, nil
			},
		},
		{
			Name:        "list_trades",
			Title:       "Trades in a year",
			Description: "List a tax year's share, crypto and fund trades, sorted by date. qty is scaled by 100,000,000; total is EUR paid (buy) or received (sell).",
			Input:       object(map[string]any{"year": yearProp}),
			ReadOnly:    true, Idempotent: true,
			run: func(args json.RawMessage) (any, error) {
				var a struct {
					Year int `json:"year"`
				}
				if err := decode(args, &a); err != nil {
					return nil, err
				}
				y := s.year(a.Year)
				return map[string]any{"year": y, "trades": s.a.TradesIn(y)}, nil
			},
		},
		{
			Name:        "list_files",
			Title:       "Imported files",
			Description: "List imported files in import order with their SHA-256, detected format (profile), import time and how many records and trades each produced.",
			Input:       object(nil),
			ReadOnly:    true, Idempotent: true,
			run: func(args json.RawMessage) (any, error) {
				if err := decode(args, &struct{}{}); err != nil {
					return nil, err
				}
				return map[string]any{"files": s.a.S.Files()}, nil
			},
		},
		{
			Name:  "list_profiles",
			Title: "Supported file formats",
			Description: "List the bank and broker export formats taxfold can read, the columns each needs, whether each has been verified against a real export, " +
				"and whether it is one the person added themselves (custom).",
			Input:    object(nil),
			ReadOnly: true, Idempotent: true,
			run: func(args json.RawMessage) (any, error) {
				if err := decode(args, &struct{}{}); err != nil {
					return nil, err
				}
				type profile struct {
					Name        string   `json:"name"`
					Institution string   `json:"institution"`
					Verified    bool     `json:"verified"`
					Custom      bool     `json:"custom"`
					Columns     []string `json:"columns"`
					Notes       string   `json:"notes"`
				}
				out := []profile{}
				for _, p := range s.a.Profiles() {
					out = append(out, profile{p.Name, p.Institution, p.Verified, p.Custom, append([]string{}, p.Headers...), p.Notes})
				}
				return map[string]any{"profiles": out}, nil
			},
		},
		{
			Name:  "get_settings",
			Title: "Settings",
			Description: "Show the facts taxfold cannot read from files: PAYE status, marginal income tax rate, any exit-tax override, and per institution whether DIRT is deducted at source. " +
				"Agents cannot change settings; ask the person to run `taxfold settings` or use the Settings page.",
			Input:    object(nil),
			ReadOnly: true, Idempotent: true,
			run: func(args json.RawMessage) (any, error) {
				if err := decode(args, &struct{}{}); err != nil {
					return nil, err
				}
				return map[string]any{"settings": s.a.S.Settings(), "institutions": nonNil(s.a.Institutions())}, nil
			},
		},
		{
			Name:        "get_review_queue",
			Title:       "Queued changes",
			Description: "List classification changes waiting for the person to review, with each record's details, and the changes already applied (history).",
			Input:       object(nil),
			ReadOnly:    true, Idempotent: true,
			run: func(args json.RawMessage) (any, error) {
				if err := decode(args, &struct{}{}); err != nil {
					return nil, err
				}
				return s.reviewQueue(), nil
			},
		},
		{
			Name:  "list_deadlines",
			Title: "Deadlines",
			Description: "Every dated thing to do, oldest first: filing and payment deadlines from each tax year's checklist, and upcoming 8-year deemed disposals of fund units still held. " +
				"past is true for dates before today.",
			Input:    object(nil),
			ReadOnly: true, Idempotent: true,
			run: func(args json.RawMessage) (any, error) {
				if err := decode(args, &struct{}{}); err != nil {
					return nil, err
				}
				return s.a.Deadlines()
			},
		},
		{
			Name:  "get_summary",
			Title: "Year by year",
			Description: "Every year with records side by side: interest, dividends and fund distributions as received, fees paid, and realised CGT gains and losses, " +
				"with a per-institution breakdown. Euro amounts; payments not in euro without an exchange rate are counted in not_in_eur and left out. Descriptive, not tax figures.",
			Input:    object(nil),
			ReadOnly: true, Idempotent: true,
			run: func(args json.RawMessage) (any, error) {
				if err := decode(args, &struct{}{}); err != nil {
					return nil, err
				}
				return s.a.Summary()
			},
		},
		{
			Name:  "get_plan",
			Title: "Tax planning",
			Description: "What the person could still do in a tax year: tax_free (further gains the CGT exemption and losses still cover), when CGT on a sale is due, " +
				"holdings with break-even and tax-free-up-to prices per unit (taxfold has no market prices), and 4-week rule warnings. Suggestions, not advice; the person decides.",
			Input:    object(map[string]any{"year": yearProp}),
			ReadOnly: true, Idempotent: true,
			run: func(args json.RawMessage) (any, error) {
				var in struct {
					Year int `json:"year"`
				}
				if err := decode(args, &in); err != nil {
					return nil, err
				}
				if in.Year == 0 {
					in.Year = s.a.Years()[0]
				}
				return s.a.Plan(in.Year)
			},
		},
		{
			Name:        "get_glossary",
			Title:       "Glossary",
			Description: "Plain-English meanings of the tax terms taxfold uses (CGT, DIRT, DWT, exit tax, deemed disposal, Form 11, the 4-week rule...), each with its Revenue source. Optional query filters by name.",
			Input:       object(map[string]any{"query": map[string]any{"type": "string", "description": "part of a term, e.g. \"exit\""}}),
			ReadOnly:    true, Idempotent: true,
			run: func(args json.RawMessage) (any, error) {
				var in struct {
					Query string `json:"query"`
				}
				if err := decode(args, &in); err != nil {
					return nil, err
				}
				return s.a.Glossary(in.Query), nil
			},
		},
		{
			Name:  "get_reliefs",
			Title: "Credits and reliefs",
			Description: "The PAYE credits and reliefs the person entered for a tax year (health expenses, rent, remote working, tuition fees, flat-rate expenses, pension contributions): " +
				"what each allows, the estimated tax saved, the Form 12 panel and Form 11 line, and the four-year claim deadline. Read-only: claims are entered by the person.",
			Input:    object(map[string]any{"year": yearProp}),
			ReadOnly: true, Idempotent: true,
			run: func(args json.RawMessage) (any, error) {
				var in struct {
					Year int `json:"year"`
				}
				if err := decode(args, &in); err != nil {
					return nil, err
				}
				if in.Year == 0 {
					in.Year = s.a.Years()[0]
				}
				return s.a.Reliefs(in.Year)
			},
		},
		{
			Name:  "get_filing_sheet",
			Title: "Filing sheet",
			Description: "Where each figure goes on the forms for a tax year (Form 12 or Form 11, and CG1), in form order, with line numbers from Revenue's paper forms. " +
				"Lines with status \"check\" depend on something taxfold cannot tell (for example the bank's country); options lists the candidates. taxfold never files anything.",
			Input:    object(map[string]any{"year": yearProp}),
			ReadOnly: true, Idempotent: true,
			run: func(args json.RawMessage) (any, error) {
				var in struct {
					Year int `json:"year"`
				}
				if err := decode(args, &in); err != nil {
					return nil, err
				}
				if in.Year == 0 {
					ys := s.a.Years()
					if len(ys) == 0 {
						return nil, errors.New("no tax year has data yet: import a file first")
					}
					in.Year = ys[0]
				}
				return s.a.FilingSheet(in.Year)
			},
		},
		{
			Name:  "list_values",
			Title: "Values the person entered",
			Description: "Values no file holds that the person typed in: coin prices (valuing crypto rewards) and the market values that settle a merger or spin-off. " +
				"Removed ones are listed with removed_at. You cannot add or remove values: if one is missing (e.g. a crypto.rewards or cgt.action flag), tell the person " +
				"which figures are needed and that they can enter them with `taxfold value` or on the Values page.",
			Input:    object(nil),
			ReadOnly: true, Idempotent: true,
			run: func(args json.RawMessage) (any, error) {
				if err := decode(args, &struct{}{}); err != nil {
					return nil, err
				}
				return s.a.Values(), nil
			},
		},
		{
			Name:  "run_checks",
			Title: "Completeness checks",
			Description: "Look for signs a tax year's records are incomplete: statements that start late or stop early, months with no records, and transfers between own accounts with only one side imported. " +
				"Accounts with too few records to judge are listed as not checked, with the reason. Findings are prompts to ask the person, not errors.",
			Input:    object(map[string]any{"year": yearProp}),
			ReadOnly: true, Idempotent: true,
			run: func(args json.RawMessage) (any, error) {
				var a struct {
					Year int `json:"year"`
				}
				if err := decode(args, &a); err != nil {
					return nil, err
				}
				return s.a.Checks(s.year(a.Year)), nil
			},
		},
		{
			Name:  "test_mapping",
			Title: "Test a file format description",
			Description: "For a bank export no format in list_profiles reads: try a mapping (a JSON description of the file's columns) on a sample file, without saving or importing anything. " +
				"Returns every unreadable row, problems (no records, implausible dates, all-zero amounts) and the first records. ok=true means it can be saved. " +
				"You cannot save it: show the person the mapping and ask them to run `taxfold mapping add MAPPING.json FILE` or use the Formats page. " +
				"Mapping fields: name (lower-case, dashes), institution, headers (columns that identify the file), date {column, formats e.g. [\"DD/MM/YYYY\"]}, " +
				"amount {column} or {debit, credit}, optional fee and negate, currency {column and/or default e.g. \"EUR\"}, description [columns], " +
				"optional account {column, redact}, keep_if {column, equals[]}, kinds [{column, contains, kind}]. Column names are matched ignoring case.",
			Input: object(map[string]any{
				"path":    map[string]any{"type": "string", "description": "Path to a sample export from the bank."},
				"mapping": map[string]any{"type": "object", "description": "The mapping to test."},
			}, "path", "mapping"),
			ReadOnly: true, Idempotent: true,
			run: func(args json.RawMessage) (any, error) {
				var a struct {
					Path    string          `json:"path"`
					Mapping json.RawMessage `json:"mapping"`
				}
				if err := decode(args, &a); err != nil {
					return nil, err
				}
				if a.Path == "" || len(a.Mapping) == 0 {
					return nil, invalidParams("path and mapping are required")
				}
				raw, err := readSample(a.Path)
				if err != nil {
					return nil, err
				}
				return s.a.TestMapping(a.Mapping, a.Path, raw)
			},
		},
		{
			Name:  "import_file",
			Title: "Import a statement",
			Description: "Import a CSV statement or trade history from a path on this computer. The format is detected from its columns unless profile is given. " +
				"The file is stored unchanged by SHA-256; importing the same bytes again changes nothing. Classification rules then run on rows no person has classified.",
			Input: object(map[string]any{
				"path":    map[string]any{"type": "string", "description": "Path to the file. Relative paths are relative to where taxfold mcp was started."},
				"profile": map[string]any{"type": "string", "description": "Force a format from list_profiles instead of detecting it."},
			}, "path"),
			Idempotent: true,
			run: func(args json.RawMessage) (any, error) {
				var a struct {
					Path    string `json:"path"`
					Profile string `json:"profile"`
				}
				if err := decode(args, &a); err != nil {
					return nil, err
				}
				if a.Path == "" {
					return nil, invalidParams("path is required")
				}
				return importFile(s.a, a.Path, a.Profile)
			},
		},
		{
			Name:  "queue_kind_change",
			Title: "Suggest a reclassification",
			Description: "Queue a change to one record's kind (what it is for tax purposes). It does NOT take effect: the person reviews the queue and applies it themselves. " +
				"Queueing again for the same record replaces the earlier suggestion. Explain your reason to the person.",
			Input: object(map[string]any{
				"record_id": map[string]any{"type": "string", "description": "A record ID from list_records."},
				"kind":      map[string]any{"type": "string", "enum": kindNames()},
			}, "record_id", "kind"),
			Idempotent: true,
			run: func(args json.RawMessage) (any, error) {
				var a struct {
					RecordID string `json:"record_id"`
					Kind     string `json:"kind"`
				}
				if err := decode(args, &a); err != nil {
					return nil, err
				}
				if a.RecordID == "" || a.Kind == "" {
					return nil, invalidParams("record_id and kind are required")
				}
				if err := s.a.QueueKind(a.RecordID, a.Kind); err != nil {
					return nil, err
				}
				return map[string]any{
					"queued":  map[string]string{"record_id": a.RecordID, "kind": a.Kind},
					"pending": len(s.a.S.Queue()),
					"next":    "Queued only. Ask the person to review and apply it with `taxfold review apply` or the Review page.",
				}, nil
			},
		},
	}
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

type queued struct {
	RecordID    string     `json:"record_id"`
	Date        string     `json:"date"`
	Institution string     `json:"institution"`
	Amount      string     `json:"amount"`
	Description string     `json:"description"`
	From        model.Kind `json:"from"`
	To          model.Kind `json:"to"`
	At          string     `json:"at"`
}

func (s *Server) reviewQueue() map[string]any {
	q := []queued{}
	for _, e := range s.a.S.Queue() {
		r, _ := s.a.S.Record(e.RecordID)
		q = append(q, queued{e.RecordID, r.Date, r.Institution, r.Amount.String(), r.Description, e.From, e.To, e.At})
	}
	return map[string]any{
		"pending": q,
		"applied": s.a.S.History(),
		"next":    "Only the person can apply or discard queued changes (`taxfold review apply` / `taxfold review discard`).",
	}
}

// plainErr drops the absolute path an os error carries, so tool output names
// only the file.
func plainErr(err error) error {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err
	}
	return err
}

// readSample reads a local file for a tool, with the same limits as import.
func readSample(path string) ([]byte, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	fi, err := os.Stat(abs)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", filepath.Base(path), plainErr(err))
	}
	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("read %s: not a regular file", filepath.Base(path))
	}
	if fi.Size() > maxImport {
		return nil, fmt.Errorf("read %s: %d bytes is over the %d MB limit", filepath.Base(path), fi.Size(), maxImport>>20)
	}
	raw, err := os.ReadFile(abs)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", filepath.Base(path), plainErr(err))
	}
	return raw, nil
}

func importFile(a *app.App, path, profile string) (any, error) {
	raw, err := readSample(path)
	if err != nil {
		return nil, err
	}
	o, err := a.Import(filepath.Base(path), raw, profile)
	if err != nil {
		return nil, fmt.Errorf("import %s: %w", filepath.Base(path), plainErr(err))
	}
	r := o.Result
	out := map[string]any{
		"file":      filepath.Base(path),
		"sha256":    r.FileHash,
		"duplicate": o.Duplicate,
		"profile":   r.Profile,
	}
	if !o.Duplicate {
		warnings := r.Warnings
		if warnings == nil {
			warnings = []string{}
		}
		out["institution"] = r.Institution
		out["verified_format"] = r.Verified
		out["records"] = len(r.Records)
		out["trades"] = len(r.Trades)
		out["skipped_rows"] = r.Skipped
		out["warnings"] = warnings
	}
	return out, nil
}
