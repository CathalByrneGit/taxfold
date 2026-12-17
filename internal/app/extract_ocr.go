package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/CathalByrneGit/taxfold/internal/assist"
	"github.com/CathalByrneGit/taxfold/internal/ocr"
	"github.com/CathalByrneGit/taxfold/internal/pdf"
	"github.com/CathalByrneGit/taxfold/internal/store"
)

const (
	// readerPleias is the ReadName setting for the built-in OCR reader.
	readerPleias   = "pleias"
	readerProvider = "pdf-reader"
	readerModel    = "Pleias-OCR"
)

// readPages turns page images into rows of text; tests replace it.
var readPages = func(ctx context.Context, images [][]byte) ([][][]string, error) {
	r, err := ocr.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	out := make([][][]string, len(images))
	for i, img := range images {
		if out[i], err = r.Page(ctx, img); err != nil {
			return nil, fmt.Errorf("page %d: %w", i+1, err)
		}
	}
	return out, nil
}
var readerInstalled = ocr.Installed

func (a *App) prepareOCR(e *Extraction, hashes []string) {
	e.ocr = true
	e.Destination = Destination{Provider: readerProvider, Model: readerModel, Endpoint: "inside taxfold", Local: true}
	switch {
	case !a.S.Settings().Model.Enabled:
		e.Blocked = "AI is off; turn it on in settings first"
	case !readerInstalled():
		e.Blocked = "the PDF reader is not installed in " + ocr.Dir() + "; see the README, or choose the Ask model for reading PDFs in settings"
	}
	sys := "taxfold reads the text on these page images with Pleias-OCR, picks out the lines with a date, an amount and a balance, and checks them against the running balance."
	user := fmt.Sprintf("%d page image(s), %d KB:\n%s", len(hashes), e.ImageBytes>>10, strings.Join(hashes, "\n"))
	sum := sha256.Sum256([]byte(sys + "\x00" + user))
	e.Prompt = &assist.Prompt{System: sys, User: user, SHA256: hex.EncodeToString(sum[:])}
}

// readWithOCR reads the scanned pages and returns them in the same shape a
// model's reply has, so both go through the same checks.
func (a *App) readWithOCR(ctx context.Context, e *Extraction) (string, error) {
	images := make([][]byte, len(e.pageImages))
	for i, img := range e.pageImages {
		images[i] = img.Data
	}
	pages, readErr := readPages(ctx, images)
	var reply string
	if readErr == nil {
		b, err := json.Marshal(parseStatement(pages))
		if err != nil {
			return "", err
		}
		reply = string(b)
	}
	call := store.ModelCall{Purpose: purposeExtractStatement, Provider: readerProvider, Endpoint: e.Endpoint, Model: readerModel,
		PromptSHA256: e.Prompt.SHA256, FileSHA256: e.FileSHA256, Outcome: "ok"}
	if readErr != nil {
		call.Outcome = readErr.Error()
	} else {
		sum := sha256.Sum256([]byte(reply))
		call.ReplySHA256 = hex.EncodeToString(sum[:])
	}
	if err := a.S.RecordModelCall(call); err != nil {
		return "", fmt.Errorf("record model call: %w", err)
	}
	return reply, readErr
}

// readerRows is the TextName setting for reading text pages without a model.
const readerRows = "taxfold"

func (a *App) prepareTextRows(e *Extraction, raw []byte) error {
	pages, err := pdf.TextPages(raw)
	if err != nil {
		return err
	}
	e.Text = true
	e.Destination = Destination{Provider: readerProvider, Model: readerRows, Endpoint: "inside taxfold", Local: true}
	for _, n := range e.Selected {
		rows := [][]string{}
		for _, l := range pages[n-1].Lines {
			rows = append(rows, []string{l.Text()})
		}
		e.textRows = append(e.textRows, rows)
	}
	if looksLikeTrades(e.textRows) {
		e.Blocked = "this looks like a trading statement (symbols, quantities and prices), not a bank statement. Export it from your broker as CSV or Excel and import that"
	}
	return nil
}

func looksLikeTrades(pages [][][]string) bool {
	for _, rows := range pages {
		for _, cells := range rows {
			l := strings.ToLower(strings.Join(cells, " "))
			if strings.Contains(l, "symbol") && strings.Contains(l, "quantity") && strings.Contains(l, "price") {
				return true
			}
		}
	}
	return false
}

// readTextRows needs no model, so nothing is sent or logged as a model call.
func readTextRows(e *Extraction) (string, error) {
	st := parseStatement(e.textRows)
	for i := range st.Rows {
		st.Rows[i].Page = e.Selected[st.Rows[i].Page-1]
	}
	for i := range st.Unreadable {
		st.Unreadable[i].Page = e.Selected[st.Unreadable[i].Page-1]
	}
	b, err := json.Marshal(st)
	return string(b), err
}

type readStatement struct {
	Institution string           `json:"institution"`
	Currency    string           `json:"currency"`
	Opening     string           `json:"opening_balance"`
	Closing     string           `json:"closing_balance"`
	Rows        []readRow        `json:"rows"`
	Unreadable  []readUnreadable `json:"unreadable"`
}

type readRow struct {
	Page        int    `json:"page"`
	Date        string `json:"date"`
	Description string `json:"description"`
	Amount      string `json:"amount"`
	Balance     string `json:"balance"`
}

type readUnreadable struct {
	Page int    `json:"page"`
	Note string `json:"note"`
}

var (
	leadingDate = regexp.MustCompile(`^\W*(\d{1,2}[/.\-]\d{1,2}[/.\-](?:\d{4}|\d{2})|\d{4}-\d{2}-\d{2}|\d{1,2} ?[A-Za-z]{3,9}\.? ?,? ?\d{4}|[A-Za-z]{3,9}\.? ?\d{1,2}, ?\d{4})\b`)
	// An amount of money. OCR confuses commas and full stops, so either may
	// separate thousands or cents; the last two digits are always the cents.
	moneyText = regexp.MustCompile(`(?:^|\s)([-−+(]?\s?[€£$]?\s?-?(?:\d{1,3}(?:[,.]\d{3})+|\d+)[.,]\d{2})\)?[.,:'"]*(?:\s|$)`)
)

func parseDate(s string) (string, bool) {
	s = strings.NewReplacer(".", "/", "-", "/", ",", " ").Replace(s)
	s = strings.Join(strings.Fields(s), " ")
	for _, layout := range []string{"2/1/2006", "2/1/06", "2006/1/2", "2 Jan 2006", "2Jan2006", "2 January 2006", "2 Jan/ 2006", "Jan 2 2006", "Jan/ 2 2006", "January 2 2006"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.Format("2006-01-02"), true
		}
	}
	return "", false
}

// cents normalises a matched amount to "-1234.56".
func cents(s string) string {
	neg := strings.ContainsAny(s, "-−(")
	var digits []rune
	for _, c := range s {
		if c >= '0' && c <= '9' {
			digits = append(digits, c)
		}
	}
	out := string(digits[:len(digits)-2]) + "." + string(digits[len(digits)-2:])
	if neg {
		out = "-" + out
	}
	return out
}

// amountsIn finds the amounts of money in a line and where the first begins.
func amountsIn(s string) (amounts []string, at []int) {
	for off := 0; off < len(s); {
		m := moneyText.FindStringSubmatchIndex(s[off:])
		if m == nil {
			break
		}
		amounts, at = append(amounts, cents(s[off+m[2]:off+m[3]])), append(at, off+m[2])
		off += m[3] // the separator after one amount also starts the next
	}
	return amounts, at
}

var (
	anyAmount  = regexp.MustCompile(`(?:\d{1,3}(?:[,.]\d{3})+|\d+)[.,]\d{2}`)
	afterMoney = regexp.MustCompile(`(?i)\b(?:CR|DR|EUR|GBP|USD)\b`)
)

// endsLine reports whether s is only amounts, signs and currencies. An amount
// and a balance are the last things on a transaction's line; numbers with
// words between them are a note, such as an exchange rate.
func endsLine(s string) bool {
	s = afterMoney.ReplaceAllString(anyAmount.ReplaceAllString(s, ""), "")
	return !strings.ContainsFunc(s, func(c rune) bool { return unicode.IsLetter(c) || unicode.IsDigit(c) })
}

// parseStatement picks the transactions out of pages of text rows. A
// transaction is a line ending in an amount and a balance, with a date on it
// or on a line above. Anything that looks like one but cannot be read is
// reported, never guessed (AGENTS.md #7).
func parseStatement(pages [][][]string) readStatement {
	st := readStatement{Currency: "EUR", Rows: []readRow{}, Unreadable: []readUnreadable{}}
	date := ""
	for p, rows := range pages {
		for _, cells := range rows {
			text := strings.Join(cells, "  ")
			rest, dated := text, false
			if m := leadingDate.FindStringSubmatchIndex(text); m != nil {
				if d, ok := parseDate(text[m[2]:m[3]]); ok {
					date, dated, rest = d, true, text[m[1]:]
				}
			}
			amounts, at := amountsIn(rest)
			lower := strings.ToLower(text)
			if len(amounts) > 0 && strings.Contains(lower, "balance") {
				switch {
				case strings.Contains(lower, "opening") || strings.Contains(lower, "brought forward"):
					if st.Opening == "" {
						st.Opening = amounts[len(amounts)-1]
					}
					continue
				case strings.Contains(lower, "closing") || strings.Contains(lower, "carried forward"):
					st.Closing = amounts[len(amounts)-1]
					continue
				}
			}
			n := len(amounts)
			switch {
			case n >= 2 && date != "" && endsLine(rest[at[n-2]:]):
				if len(st.Rows) == 0 {
					switch money := rest[at[n-2]:]; {
					case strings.Contains(money, "£"):
						st.Currency = "GBP"
					case strings.Contains(money, "$"):
						st.Currency = "USD"
					}
				}
				desc := strings.Trim(strings.Join(strings.Fields(rest[:at[n-2]]), " "), " .,:-|")
				if desc == "" {
					desc = "(no description read)"
				}
				st.Rows = append(st.Rows, readRow{Page: p + 1, Date: date, Description: desc, Amount: amounts[n-2], Balance: amounts[n-1]})
			case dated && strings.ContainsAny(rest, "0123456789"):
				st.Unreadable = append(st.Unreadable, readUnreadable{Page: p + 1, Note: fmt.Sprintf("an amount and a balance on the line %q", truncate(strings.Join(cells, " "), 120))})
			}
		}
	}
	return st
}
