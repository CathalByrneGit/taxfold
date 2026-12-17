package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/CathalByrneGit/taxfold/internal/assist"
	"github.com/CathalByrneGit/taxfold/internal/ingest"
	"github.com/CathalByrneGit/taxfold/internal/llm"
	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/money"
	"github.com/CathalByrneGit/taxfold/internal/pdf"
	"github.com/CathalByrneGit/taxfold/internal/store"
)

const (
	purposeExtractStatement = "extract_statement"
	// maxExtractPages bounds one extraction: a monthly statement, not a year.
	maxExtractPages = 10
	// maxExtractImageBytes bounds what one extraction sends.
	maxExtractImageBytes = 25 << 20
	// localOnlyImages explains why page images never go to a cloud model.
	localOnlyImages = "scanned pages cannot be redacted, so taxfold only sends them to a model on this computer"
)

// ExtractedRow is one transaction a model read from a page, after checks.
type ExtractedRow struct {
	Page        int          `json:"page"`
	Date        string       `json:"date"`
	Description string       `json:"description"`
	Amount      money.Amount `json:"amount"`
}

// Extraction reads a scanned PDF statement with a vision model. The result
// is a proposed CSV that taxfold checks against the statement's balances;
// the person imports it (AGENTS.md #8).
type Extraction struct {
	File       string `json:"file"`
	FileSHA256 string `json:"file_sha256"`
	Pages      int    `json:"pages"` // how many pages were chosen
	TotalPages int    `json:"total_pages"`
	Selected   []int  `json:"selected"`
	Text       bool   `json:"text"` // the pages have real text, so text is sent, not images
	ImageBytes int    `json:"image_bytes"`
	Destination
	Prompt  *assist.Prompt `json:"prompt"`
	Skipped []string       `json:"skipped"` // images the reader could not use

	Sent        bool           `json:"sent"`
	Institution string         `json:"institution,omitempty"`
	Currency    string         `json:"currency,omitempty"`
	Opening     *money.Amount  `json:"opening_balance,omitempty"`
	Closing     *money.Amount  `json:"closing_balance,omitempty"`
	Rows        []ExtractedRow `json:"rows"`
	RowProblems []string       `json:"row_problems"`
	Problems    []string       `json:"problems"`
	Warnings    []string       `json:"warnings"`
	OK          bool           `json:"ok"` // every row read and the balances reconcile
	CSV         string         `json:"csv,omitempty"`
	CSVName     string         `json:"csv_name,omitempty"`
	Invalid     string         `json:"invalid,omitempty"`
	Reply       string         `json:"reply,omitempty"`

	images      []llm.Image
	pageImages  []llm.Image // the largest image on each page, for the PDF reader
	ocr         bool
	textRows    [][][]string // text pages for taxfold's own row reader, one per chosen page
	pagePrompts []*assist.Prompt
	promptPages []int
}

// PrepareExtraction reads the PDF's page images and shows what would be
// sent and where, without sending anything. Page images go only to a model
// on this computer, whatever the cloud setting.
// An optional page selection such as "1-3" limits what is read.
func (a *App) PrepareExtraction(name string, raw []byte, pageSpec ...string) (*Extraction, error) {
	pages, err := pdf.Pages(raw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(name), err)
	}
	chosen, err := parsePages(strings.Join(pageSpec, ","), len(pages))
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(raw)
	e := &Extraction{File: filepath.Base(name), FileSHA256: hex.EncodeToString(sum[:]), Pages: len(chosen), TotalPages: len(pages), Selected: chosen,
		Destination: a.destination(), Skipped: []string{}, Rows: []ExtractedRow{}, RowProblems: []string{}, Problems: []string{}, Warnings: []string{}}
	if ps, from := textPrompts(raw, chosen); len(ps) > 0 {
		if a.S.Settings().Model.TextName != "" {
			return e, a.prepareTextPleias(e, raw)
		}
		e.Text, e.pagePrompts, e.promptPages, e.Prompt = true, ps, from, combinedPrompt(ps)
		if e.Blocked == "" && !e.Local {
			e.Blocked = "taxfold only sends statement pages to a model on this computer"
		}
		return e, nil
	}
	if len(chosen) > maxExtractPages {
		return nil, fmt.Errorf("%s: %d scanned pages is too many at once. Choose up to %d in the Pages box, for example 1-3", e.File, len(chosen), maxExtractPages)
	}
	var hashes []string
	for _, n := range chosen {
		p := pages[n-1]
		e.Skipped = append(e.Skipped, p.Skipped...)
		if len(p.Images) == 0 {
			if p.HasText {
				return nil, fmt.Errorf("page %d of %s is a text page, not a scan: no model is needed. Import it with `taxfold import` (Bank of Ireland statements are read directly), or export CSV from your bank", p.Number, e.File)
			}
			return nil, fmt.Errorf("page %d of %s has no image taxfold can read%s", p.Number, e.File, skippedNote(p.Skipped))
		}
		largest := p.Images[0]
		for _, img := range p.Images {
			if len(img.Data) > len(largest.Data) {
				largest = img
			}
		}
		e.pageImages = append(e.pageImages, llm.Image{MIME: largest.MIME, Data: largest.Data})
		for _, img := range p.Images {
			e.images = append(e.images, llm.Image{MIME: img.MIME, Data: img.Data})
			e.ImageBytes += len(img.Data)
			h := sha256.Sum256(img.Data)
			hashes = append(hashes, hex.EncodeToString(h[:]))
		}
	}
	if e.ImageBytes > maxExtractImageBytes {
		return nil, fmt.Errorf("%s's images total %d MB; the limit is %d MB", e.File, e.ImageBytes>>20, maxExtractImageBytes>>20)
	}
	if a.S.Settings().Model.ReadName == readerPleias {
		a.prepareOCR(e, hashes)
		return e, nil
	}
	e.Prompt = assist.StatementPrompt(len(chosen), hashes)
	if e.Blocked == "" && !e.Local {
		e.Blocked = localOnlyImages
	}
	return e, nil
}

func skippedNote(s []string) string {
	if len(s) == 0 {
		return ""
	}
	return ": " + strings.Join(s, "; ")
}

// SendExtraction sends the page images, logs the call, keeps the PDF as a
// blob, and checks every row and the balances. It returns the checked rows
// as a CSV for the person to import; nothing is imported here.
func (a *App) SendExtraction(ctx context.Context, name string, raw []byte, pageSpec ...string) (*Extraction, error) {
	e, err := a.PrepareExtraction(name, raw, pageSpec...)
	if err != nil {
		return nil, err
	}
	if e.Blocked != "" {
		return e, fmt.Errorf("%w: %s", errNotSent, e.Blocked)
	}
	var reply string
	switch {
	case e.textRows != nil:
		reply, err = a.readTextPDF(ctx, e, raw)
	case e.ocr:
		reply, err = a.readWithOCR(ctx, e)
	case e.Text:
		reply, err = a.readTextPages(ctx, e)
	default:
		reply, err = a.callModel(ctx, purposeExtractStatement, e.Prompt, e.FileSHA256, e.images)
	}
	if err != nil {
		e.Sent = !errors.Is(err, errNotSent)
		return e, err
	}
	e.Sent = true
	if err := store.WriteBlob(a.Dir, e.FileSHA256, raw); err != nil {
		return e, err
	}
	obj, err := llm.ExtractJSON(reply)
	if err != nil {
		e.Invalid, e.Reply = err.Error(), truncate(reply, maxReplyShown)
		return e, nil
	}
	if err := a.checkExtraction(e, obj); err != nil {
		e.Invalid, e.Reply = err.Error(), truncate(reply, maxReplyShown)
		return e, nil
	}
	return e, nil
}

var isoCurrency = regexp.MustCompile(`^[A-Z]{3}$`)

// flexString accepts a JSON string or number and keeps its text, so amounts
// are parsed by taxfold rather than as floats.
type flexString string

func (f *flexString) UnmarshalJSON(b []byte) error {
	if len(b) > 0 && b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		*f = flexString(s)
		return nil
	}
	if string(b) == "null" {
		*f = ""
		return nil
	}
	if _, err := strconv.ParseFloat(string(b), 64); err != nil {
		return fmt.Errorf("not a number: %s", b)
	}
	*f = flexString(b)
	return nil
}

func (a *App) checkExtraction(e *Extraction, obj string) error {
	var r struct {
		Institution string     `json:"institution"`
		Currency    string     `json:"currency"`
		Opening     flexString `json:"opening_balance"`
		Closing     flexString `json:"closing_balance"`
		Rows        []struct {
			Page        int        `json:"page"`
			Date        string     `json:"date"`
			Description string     `json:"description"`
			Amount      flexString `json:"amount"`
			Balance     flexString `json:"balance"`
		} `json:"rows"`
		Unreadable []struct {
			Page int    `json:"page"`
			Note string `json:"note"`
		} `json:"unreadable"`
	}
	if err := json.Unmarshal([]byte(obj), &r); err != nil {
		return fmt.Errorf("the model's reply is not in the expected shape: %w", err)
	}
	e.Institution = strings.TrimSpace(r.Institution)
	if e.Institution == "" {
		e.Institution = "Unknown bank"
		e.Warnings = append(e.Warnings, "the bank's name was not read; set it in the CSV if you know it")
	}
	e.Currency = strings.ToUpper(strings.TrimSpace(r.Currency))
	if !isoCurrency.MatchString(e.Currency) {
		e.Problems = append(e.Problems, fmt.Sprintf("currency %q is not an ISO code such as EUR", r.Currency))
		e.Currency = "EUR"
	}
	for _, u := range r.Unreadable {
		e.Problems = append(e.Problems, fmt.Sprintf("page %d: could not read %s", u.Page, strings.TrimSpace(u.Note)))
	}
	latest := a.now().AddDate(1, 0, 0).Format(model.DateLayout)
	var balances []*int64
	for i, row := range r.Rows {
		where := fmt.Sprintf("row %d (page %d)", i+1, row.Page)
		if e.Text && !slices.Contains(e.Selected, row.Page) || !e.Text && (row.Page < 1 || row.Page > e.Pages) {
			e.RowProblems = append(e.RowProblems, fmt.Sprintf("%s: page %d does not exist", where, row.Page))
			continue
		}
		d, err := time.Parse(model.DateLayout, strings.TrimSpace(row.Date))
		date := d.Format(model.DateLayout)
		if err != nil || date < earliestDate || date > latest {
			e.RowProblems = append(e.RowProblems, fmt.Sprintf("%s: date %q is not a plausible YYYY-MM-DD date", where, row.Date))
			continue
		}
		desc := strings.TrimSpace(row.Description)
		if desc == "" {
			e.RowProblems = append(e.RowProblems, where+": no description")
			continue
		}
		amt, err := ingest.ParseAmount(string(row.Amount), e.Currency)
		if err != nil || strings.TrimSpace(string(row.Amount)) == "" {
			e.RowProblems = append(e.RowProblems, fmt.Sprintf("%s: amount %q is not a number", where, row.Amount))
			continue
		}
		e.Rows = append(e.Rows, ExtractedRow{Page: row.Page, Date: date, Description: desc, Amount: amt})
		var after *int64
		if b := balance(string(row.Balance), e.Currency); b != nil {
			after = &b.Minor
		}
		balances = append(balances, after)
	}
	if e.Text || e.ocr {
		amounts := make([]int64, len(e.Rows))
		for i, r := range e.Rows {
			amounts[i] = r.Amount.Minor
		}
		flipped, unmatched := signsFromBalances(amounts, balances)
		for i := range e.Rows {
			e.Rows[i].Amount.Minor = amounts[i]
		}
		if flipped > 0 {
			e.Warnings = append(e.Warnings, fmt.Sprintf("taxfold corrected money in or out on %d row(s), using the statement's running balance", flipped))
		}
		if len(e.Rows) > 0 {
			e.Warnings = append(e.Warnings, "the first row has no balance before it to check against, so check whether it is money in or out")
		}
		if unmatched > 0 {
			e.Warnings = append(e.Warnings, fmt.Sprintf("%d row(s) do not match the running balance (or follow a line that was missed): check those against the PDF", unmatched))
		}
	}
	if len(e.Rows) == 0 {
		e.Problems = append(e.Problems, "no transactions were read")
	}
	e.Opening = balance(string(r.Opening), e.Currency)
	e.Closing = balance(string(r.Closing), e.Currency)
	partial := e.Pages < e.TotalPages
	switch {
	case partial:
		e.Warnings = append(e.Warnings, "you chose only some pages, so the rows cannot be checked against the statement's balances: compare them with the PDF")
	case e.Opening == nil || e.Closing == nil:
		e.Problems = append(e.Problems, "the opening or closing balance was not read, so the rows cannot be checked against the statement")
	case len(e.RowProblems) == 0:
		sum := e.Opening.Minor
		for _, row := range e.Rows {
			sum += row.Amount.Minor
		}
		if sum != e.Closing.Minor {
			e.Problems = append(e.Problems, fmt.Sprintf("the rows do not add up: opening %s plus the rows gives %s, but the statement's closing balance is %s",
				e.Opening, money.New(sum, e.Currency), e.Closing))
		}
	}
	if len(e.RowProblems) > 0 {
		e.Problems = append(e.Problems, fmt.Sprintf("%d row(s) could not be used", len(e.RowProblems)))
	}
	e.OK = len(e.Problems) == 0 && !partial
	e.CSV, e.CSVName = e.toCSV(), strings.TrimSuffix(e.File, filepath.Ext(e.File))+".extracted.csv"
	return nil
}

func balance(s, currency string) *money.Amount {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	a, err := ingest.ParseAmount(s, currency)
	if err != nil {
		return nil
	}
	return &a
}

// toCSV writes the checked rows in the "extracted" import format, each row
// pointing back to the PDF and page.
func (e *Extraction) toCSV() string {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	w.Write([]string{"date", "description", "amount", "currency", "institution", "page", "source_pdf"})
	for _, r := range e.Rows {
		w.Write([]string{r.Date, r.Description, r.Amount.Decimal(), r.Amount.Currency, e.Institution, strconv.Itoa(r.Page), e.FileSHA256})
	}
	w.Flush()
	return buf.String()
}

// ImportExtraction imports a CSV produced by SendExtraction (possibly edited
// by the person) with the "extracted" format.
func (a *App) ImportExtraction(name string, csvData []byte) (*store.ImportOutcome, error) {
	return a.Import(name, csvData, "extracted")
}
