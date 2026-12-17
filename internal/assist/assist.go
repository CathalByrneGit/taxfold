// Package assist builds what taxfold sends to a model and nothing else: the
// smallest, redacted sample that lets a model propose a mapping (AGENTS.md
// #8). It makes no calls; internal/app sends and checks.
package assist

import (
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"

	"github.com/CathalByrneGit/taxfold/internal/ingest"
	"github.com/CathalByrneGit/taxfold/internal/model"
)

// SampleRows is how many data rows a mapping suggestion sends: enough to see
// date, amount and sign conventions, few enough to limit what leaves taxfold.
const SampleRows = 8

// Prompt is exactly what would be sent.
type Prompt struct {
	System   string `json:"system"`
	User     string `json:"user"`
	Rows     int    `json:"rows"`     // data rows included
	Redacted int    `json:"redacted"` // cells changed by redaction
	SHA256   string `json:"sha256"`   // of System and User, for the evidence log
}

// Identifier-like columns are redacted whole; elsewhere, identifier-shaped
// text is redacted where it appears.
var (
	idColumn = regexp.MustCompile(`iban|account|acct|card|ppsn|pps no|sort code|bic|swift`)
	// IBAN: country, check digits, then groups of four (optionally spaced)
	// and a short tail; a spaced tail must be digits so a following word stays.
	iban = regexp.MustCompile(`\b[A-Z]{2}\d{2}(?: ?[A-Z0-9]{4}){2,7}(?:[A-Z0-9]{1,3}| \d{1,3})?\b`)
	ppsn = regexp.MustCompile(`\b\d{7}[A-W][A-IW]?\b`)
	// eight or more digits, optionally space separated (card and account
	// numbers); dates and amounts use other separators and are left alone.
	longNumber = regexp.MustCompile(`\b\d(?: ?\d){7,}\b`)
)

// redactCell returns the cell with identifiers reduced to their last four
// characters, and whether it changed.
func redactCell(header, cell string) (string, bool) {
	if strings.TrimSpace(cell) == "" {
		return cell, false
	}
	if idColumn.MatchString(header) {
		return model.Redact(cell), true
	}
	out := cell
	for _, re := range []*regexp.Regexp{iban, ppsn, longNumber} {
		out = re.ReplaceAllStringFunc(out, model.Redact)
	}
	return out, out != cell
}

const mappingSystem = `You describe the layout of a bank statement CSV file for taxfold, a tool that organises personal tax records. You never see the whole file: only its header and a few rows, with account numbers redacted.

Reply with ONE JSON object and nothing else: a taxfold mapping with these fields.
- "name": short id for the format, lower-case letters, digits and dashes (e.g. "mybank-current").
- "institution": the bank's name if the file shows it, else "Unknown bank".
- "headers": the columns that identify this file; must include the date and amount columns. Copy names exactly from the header.
- "date": {"column": ..., "formats": [...]}. Formats use tokens YYYY, MM, M, DD, D, MMM (Jan) and separators / - . or space, e.g. "DD/MM/YYYY", "YYYY-MM-DD", "D MMM YYYY". Irish and European files are usually day first. A trailing time is ignored.
- "amount": either {"column": ...} for one signed column (money in positive), or {"debit": ..., "credit": ...} for separate money-out and money-in columns. Optional "fee": a column subtracted from the amount. Optional "negate": true if money out is shown as positive in a single column.
- "currency": {"column": ...} and/or {"default": "EUR"}.
- "description": list of columns joined to describe each payment.
- Optional "account": {"column": ..., "redact": true} for an account or IBAN column.
- Optional "keep_if": {"column": ..., "equals": [...]} to keep only rows such as completed payments.
- Optional "kinds": [{"column": ..., "contains": ..., "kind": ...}] only where a column states the type plainly. Kinds: %s.

Use only column names from the header. Do not invent columns or fields. If unsure, leave optional fields out.`

// MappingPrompt builds the prompt for proposing a mapping for a file.
func MappingPrompt(data []byte) (*Prompt, error) {
	header, rows, err := ingest.Sample(data, SampleRows)
	if err != nil {
		return nil, fmt.Errorf("read file: %w", err)
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("the file has a header but no rows to show")
	}
	p := &Prompt{Rows: len(rows)}
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	w.Write(header)
	for _, r := range rows {
		out := make([]string, len(r))
		for i, cell := range r {
			col := ""
			if i < len(header) {
				col = header[i]
			}
			var changed bool
			if out[i], changed = redactCell(col, strings.TrimSpace(cell)); changed {
				p.Redacted++
			}
		}
		w.Write(out)
	}
	w.Flush()
	kinds := make([]string, len(model.Kinds))
	for i, k := range model.Kinds {
		kinds[i] = string(k)
	}
	p.System = fmt.Sprintf(mappingSystem, strings.Join(kinds, ", "))
	p.User = fmt.Sprintf("Header and first %d row(s) of the file (column names lower-cased, identifiers redacted):\n\n%s", len(rows), buf.String())
	sum := sha256.Sum256([]byte(p.System + "\x00" + p.User))
	p.SHA256 = hex.EncodeToString(sum[:])
	return p, nil
}

// RedactText hides IBANs, PPSNs and long numbers in free text, as prompts do.
func RedactText(s string) string {
	out, _ := redactCell("", s)
	return out
}
