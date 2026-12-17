package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/CathalByrneGit/taxfold/internal/assist"
	"github.com/CathalByrneGit/taxfold/internal/ingest"
	"github.com/CathalByrneGit/taxfold/internal/ocr"
	"github.com/CathalByrneGit/taxfold/internal/pdf"
)

func (a *App) prepareTextPleias(e *Extraction, raw []byte) error {
	pages, err := pdf.TextPages(raw)
	if err != nil {
		return err
	}
	e.Text = true
	e.Destination = Destination{Provider: readerProvider, Model: readerModel, Endpoint: "inside taxfold", Local: true}
	for _, n := range e.Selected {
		rows := [][]string{}
		for _, l := range pages[n-1].Lines {
			rows = append(rows, []string{l.Text()})
		}
		e.textRows = append(e.textRows, rows)
	}
	switch {
	case looksLikeTrades(e.textRows):
		e.Blocked = "this looks like a trading statement (symbols, quantities and prices), not a bank statement. Export it from your broker as CSV or Excel and import that"
	case !a.S.Settings().Model.Enabled:
		e.Blocked = "AI is off; turn it on in settings first"
	case !readerInstalled():
		e.Blocked = "the PDF reader is not installed in " + ocr.Dir() + "; see the README, or choose the Ask model for reading PDFs in settings"
	}
	sys := "taxfold picks the transactions out of the text in this PDF and checks them against the running balance. If the text does not read cleanly, it renders the pages and reads them with Pleias-OCR."
	user := fmt.Sprintf("%d page(s) of %s (sha256 %s)", len(e.Selected), e.File, e.FileSHA256)
	sum := sha256.Sum256([]byte(sys + "\x00" + user))
	e.Prompt = &assist.Prompt{System: sys, User: user, SHA256: hex.EncodeToString(sum[:])}
	return nil
}

var errNoRenderer = errors.New("pdftoppm is not installed")

// renderPages draws the chosen pages of a PDF as images, with poppler's
// pdftoppm; tests replace it.
var renderPages = func(ctx context.Context, raw []byte, pages []int) ([][]byte, error) {
	bin, err := exec.LookPath("pdftoppm")
	if err != nil {
		return nil, errNoRenderer
	}
	dir, err := os.MkdirTemp("", "taxfold-pages-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	in := filepath.Join(dir, "statement.pdf")
	if err := os.WriteFile(in, raw, 0o600); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	var out [][]byte
	for _, n := range pages {
		p, base := strconv.Itoa(n), filepath.Join(dir, "page")
		cmd := exec.CommandContext(ctx, bin, "-r", "150", "-gray", "-png", "-singlefile", "-f", p, "-l", p, "-scale-to", "2400", in, base)
		if msg, err := cmd.CombinedOutput(); err != nil {
			return nil, fmt.Errorf("render page %d: %w: %s", n, err, truncate(string(msg), 300))
		}
		b, err := os.ReadFile(base + ".png")
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, nil
}

// readScore counts the rows the running balance confirms, and says whether
// the whole reading is clean: rows found, none unreadable, none contradicted.
func readScore(st readStatement) (confirmed int, clean bool) {
	amounts := make([]int64, len(st.Rows))
	balances := make([]*int64, len(st.Rows))
	for i, r := range st.Rows {
		amt, err := ingest.ParseAmount(r.Amount, st.Currency)
		if err != nil {
			return 0, false
		}
		amounts[i] = amt.Minor
		if b := balance(r.Balance, st.Currency); b != nil {
			balances[i] = &b.Minor
		}
	}
	_, unmatched := signsFromBalances(amounts, balances)
	return len(st.Rows) - unmatched, len(st.Rows) > 0 && unmatched == 0 && len(st.Unreadable) == 0
}

// readTextPDF reads a PDF that has text. The text itself is exact and instant,
// so it is used when it reads cleanly; otherwise Pleias-OCR reads the rendered
// pages, and whichever reading the running balance confirms more of is kept.
func (a *App) readTextPDF(ctx context.Context, e *Extraction, raw []byte) (string, error) {
	st := parseStatement(e.textRows)
	best, clean := readScore(st)
	if !clean {
		images, err := renderPages(ctx, raw, e.Selected)
		switch {
		case errors.Is(err, errNoRenderer):
			e.Warnings = append(e.Warnings, "the text in this PDF did not read cleanly. Install poppler-utils (it provides pdftoppm) and taxfold can read the pages with Pleias-OCR instead")
		case err != nil:
			return "", err
		default:
			pages, err := a.ocrPages(ctx, e, images)
			if err != nil {
				return "", err
			}
			if o := parseStatement(pages); len(o.Rows) > 0 {
				if n, _ := readScore(o); n > best || len(st.Rows) == 0 {
					st = o
					e.Warnings = append(e.Warnings, "the text in this PDF did not read cleanly, so Pleias-OCR read the pages as images")
				}
			}
		}
	}
	for i := range st.Rows {
		st.Rows[i].Page = e.Selected[st.Rows[i].Page-1]
	}
	for i := range st.Unreadable {
		st.Unreadable[i].Page = e.Selected[st.Unreadable[i].Page-1]
	}
	b, err := json.Marshal(st)
	return string(b), err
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
