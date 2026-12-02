package ingest

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"

	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/money"
	"github.com/CathalByrneGit/taxfold/internal/pdf"
)

// pdfLayout describes a bank's text PDF statement: a table found by its
// column headers. Amounts are matched to columns by their right edge, since
// banks right-align numbers. Every printed balance is checked against the
// running total, so a misread column stops the import instead of producing
// wrong records (AGENTS.md #7, #11).
type pdfLayout struct {
	marker   string   // lower-case text that identifies the bank's statements
	date     string   // column header labels, lower case
	details  string   //
	out, in  string   //
	balance  string   //
	dates    []string // Go layouts for the date column
	forward  string   // the opening/carried balance line
	subtotal string   // a running-total line, checked and skipped
	currency string
}

// columnTolerance is how far (points) a number's right edge may sit from
// its column header's right edge.
const columnTolerance = 25

var amountToken = regexp.MustCompile(`^-?\d{1,3}(?:,\d{3})*\.\d{2}$|^-?\d+\.\d{2}$`)

func init() {
	// Bank of Ireland current account statement. Shape checked against a
	// real statement on 2026-12-02 (shape only; no data kept).
	register(&Profile{
		Name: "boi-pdf", Institution: "Bank of Ireland", Verified: true,
		Headers: []string{"date", "transaction details", "payments - out", "payments - in", "balance"},
		Notes: "Bank of Ireland current account statement as a PDF (text, not scanned). Every printed balance is checked " +
			"against the running total; a mismatch stops the import.",
		pdf: &pdfLayout{
			marker: "bank of ireland", date: "date", details: "transaction details", out: "payments - out", in: "payments - in",
			balance: "balance", dates: []string{"02 Jan 2006", "2 Jan 2006"}, forward: "balance forward", subtotal: "subtotal",
			currency: "EUR",
		},
	})
}

// IsPDF reports whether data looks like a PDF file.
func IsPDF(data []byte) bool {
	return bytes.HasPrefix(bytes.TrimLeft(data, "\x00\t\r\n "), []byte("%PDF-"))
}

type pdfTxn struct {
	page    int
	date    string
	desc    string
	amount  money.Amount
	balance money.Amount // the running total after this line, reconciled with the printed balances
}

// parsePDF reads a text PDF statement with a known layout.
func parsePDF(data []byte, profile string) (*Result, error) {
	pages, err := pdf.TextPages(data)
	if err != nil {
		return nil, err
	}
	var all strings.Builder
	lines := 0
	for _, p := range pages {
		lines += len(p.Lines)
		for _, l := range p.Lines {
			all.WriteString(strings.ToLower(l.Text()))
			all.WriteByte('\n')
		}
	}
	if lines == 0 {
		return nil, errors.New("this PDF has no text: it looks like a scan. Read it with `taxfold extract` (a model on this computer), or export CSV from your bank")
	}
	var p *Profile
	for _, cand := range registry {
		if cand.pdf == nil || (profile != "" && cand.Name != profile) {
			continue
		}
		if strings.Contains(all.String(), cand.pdf.marker) && strings.Contains(all.String(), cand.pdf.out) && strings.Contains(all.String(), cand.pdf.in) {
			p = cand
			break
		}
	}
	if p == nil {
		if profile != "" {
			return nil, fmt.Errorf("this PDF does not look like a %s statement", profile)
		}
		return nil, errors.New("taxfold does not know this PDF's layout yet (it reads Bank of Ireland statements). Export CSV from your bank if you can")
	}
	txns, warnings, err := readPDFTable(pages, p.pdf)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", p.Name, err)
	}
	hash := Hash(data)
	res := &Result{FileHash: hash, Profile: p.Name, Institution: p.Institution, Verified: p.Verified,
		Records: []model.Record{}, Warnings: warnings}
	for i, t := range txns {
		bal := t.balance
		res.Records = append(res.Records, model.Record{
			Balance: &bal,
			ID:      fmt.Sprintf("%s-%d", hash[:12], i+1), FileHash: hash, Row: i + 1, Profile: p.Name, Institution: p.Institution,
			Account: fmt.Sprintf("PDF p.%d", t.page), Date: t.date, Amount: t.amount, Description: t.desc,
			Kind: model.KindUnknown, Withheld: money.New(0, t.amount.Currency), Version: 1,
		})
	}
	return res, nil
}

// span finds a label's words in a line and returns their left and right edges.
func span(l pdf.Line, label string) (float64, float64, bool) {
	want := strings.Fields(label)
	for i := 0; i+len(want) <= len(l.Words); i++ {
		ok := true
		for j, w := range want {
			if !strings.EqualFold(strings.TrimRight(l.Words[i+j].Text, ":"), w) {
				ok = false
				break
			}
		}
		if ok {
			return l.Words[i].X0, l.Words[i+len(want)-1].X1, true
		}
	}
	return 0, 0, false
}

type columns struct {
	detailsX0, outR, inR, balR float64
}

func findHeader(l pdf.Line, lay *pdfLayout) (columns, bool) {
	var c columns
	var ok1, ok2, ok3, ok4, ok5 bool
	_, _, ok1 = span(l, lay.date)
	c.detailsX0, _, ok2 = span(l, lay.details)
	_, c.outR, ok3 = span(l, lay.out)
	_, c.inR, ok4 = span(l, lay.in)
	_, c.balR, ok5 = span(l, lay.balance)
	return c, ok1 && ok2 && ok3 && ok4 && ok5
}

func readPDFTable(pages []pdf.TextPage, lay *pdfLayout) ([]pdfTxn, []string, error) {
	var (
		txns             []pdfTxn
		warnings         []string
		running, opening *money.Amount
		date             string
		checks, tables   int
	)
	for _, page := range pages {
		if page.Problem != "" {
			warnings = append(warnings, page.Problem+"; if it held transactions they are missing")
			continue
		}
		var cols columns
		found := false
		for _, l := range page.Lines {
			if !found {
				cols, found = findHeader(l, lay)
				if found {
					tables++
				}
				continue
			}
			where := fmt.Sprintf("page %d, line %q", page.Number, l.Text())
			var out, in, bal *money.Amount
			var dateWords, detail []string
			for _, w := range l.Words {
				if amountToken.MatchString(w.Text) {
					best, dist := "", math.Inf(1)
					for name, r := range map[string]float64{"out": cols.outR, "in": cols.inR, "bal": cols.balR} {
						if d := math.Abs(w.X1 - r); d < dist {
							best, dist = name, d
						}
					}
					if dist <= columnTolerance {
						a, err := parseAmount(w.Text, lay.currency)
						if err != nil {
							return nil, nil, fmt.Errorf("%s: %w", where, err)
						}
						switch best {
						case "out":
							out = &a
						case "in":
							in = &a
						default:
							bal = &a
						}
						continue
					}
				}
				if w.X1 < cols.detailsX0-1 {
					dateWords = append(dateWords, w.Text)
				} else {
					detail = append(detail, w.Text)
				}
			}
			if len(dateWords) > 0 {
				if d, err := parseDate(strings.Join(dateWords, " "), lay.dates...); err == nil {
					date = d
				}
			}
			text := strings.Join(detail, " ")
			lower := strings.ToLower(text)
			switch {
			case strings.Contains(lower, lay.forward):
				if bal == nil {
					return nil, nil, fmt.Errorf("%s: carried balance has no amount", where)
				}
				if running == nil {
					opening, running = bal, &money.Amount{Minor: bal.Minor, Currency: bal.Currency}
				} else if bal.Minor != running.Minor {
					return nil, nil, fmt.Errorf("%s: carried balance %s does not match the running total %s; taxfold may have misread a line, so nothing was imported", where, bal, running)
				}
				checks++
				continue
			case lay.subtotal != "" && strings.Contains(strings.ToLower(l.Text()), lay.subtotal):
				if bal != nil && running != nil {
					if bal.Minor != running.Minor {
						return nil, nil, fmt.Errorf("%s: subtotal %s does not match the running total %s; nothing was imported", where, bal, running)
					}
					checks++
				}
				continue
			}
			if out == nil && in == nil {
				continue // headings, footnotes and page furniture
			}
			if out != nil && in != nil {
				return nil, nil, fmt.Errorf("%s: an amount in both the out and in columns", where)
			}
			if running == nil {
				return nil, nil, fmt.Errorf("%s: a transaction before any opening balance", where)
			}
			if date == "" {
				return nil, nil, fmt.Errorf("%s: a transaction before any date", where)
			}
			amt := money.Amount{Currency: lay.currency}
			if out != nil {
				amt.Minor = -abs64(out.Minor)
			} else {
				amt.Minor = abs64(in.Minor)
			}
			if text == "" {
				return nil, nil, fmt.Errorf("%s: a transaction with no details", where)
			}
			running.Minor += amt.Minor
			if bal != nil {
				if bal.Minor != running.Minor {
					return nil, nil, fmt.Errorf("%s: printed balance %s does not match the running total %s; taxfold may have misread a line, so nothing was imported", where, bal, running)
				}
				checks++
			}
			txns = append(txns, pdfTxn{page: page.Number, date: date, desc: text, amount: amt, balance: *running})
		}
	}
	switch {
	case tables == 0:
		return nil, nil, errors.New("no statement table found (no line with the expected column headings)")
	case opening == nil:
		return nil, nil, errors.New("no opening balance found, so the transactions cannot be checked")
	case checks < 2 && len(txns) > 0:
		return nil, nil, errors.New("too few printed balances to check the transactions against")
	}
	return txns, warnings, nil
}

func abs64(x int64) int64 {
	if x < 0 {
		return -x
	}
	return x
}
