package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/CathalByrneGit/taxfold/internal/assist"
	"github.com/CathalByrneGit/taxfold/internal/llm"
	"github.com/CathalByrneGit/taxfold/internal/pdf"
)

// minTextPage is how much text makes a page worth sending as text. Below it
// the page is treated as a scan (a stamp or page number is not a statement).
const minTextPage = 80

// parsePages reads a selection such as "2", "1-3" or "1,4-6". Empty means
// every page.
func parsePages(spec string, total int) ([]int, error) {
	var out []int
	spec = strings.TrimSpace(spec)
	if spec == "" || strings.EqualFold(spec, "all") {
		for i := 1; i <= total; i++ {
			out = append(out, i)
		}
		return out, nil
	}
	seen := map[int]bool{}
	for _, part := range strings.Split(spec, ",") {
		from, to, isRange := strings.Cut(strings.TrimSpace(part), "-")
		a, err := strconv.Atoi(strings.TrimSpace(from))
		b := a
		if err == nil && isRange {
			b, err = strconv.Atoi(strings.TrimSpace(to))
		}
		if err != nil || a > b {
			return nil, fmt.Errorf("pages %q: write them like 2, 1-3 or 1,4", spec)
		}
		if a < 1 || b > total {
			return nil, fmt.Errorf("pages %q: the PDF has pages 1 to %d", spec, total)
		}
		for i := a; i <= b; i++ {
			if !seen[i] {
				seen[i] = true
				out = append(out, i)
			}
		}
	}
	return out, nil
}

// pageText lays a page's words out by their position, so that columns such
// as "money out" and "money in" stay apart.
func pageText(p pdf.TextPage) string {
	var b strings.Builder
	for _, l := range p.Lines {
		col := 0
		for _, w := range l.Words {
			at := int(w.X0 / 5)
			if col > 0 && at <= col {
				at = col + 1
			}
			// Long runs of spaces cost tokens and add nothing past a point.
			pad := min(at-col, 12)
			b.WriteString(strings.Repeat(" ", max(pad, 0)))
			b.WriteString(w.Text)
			col = at + len(w.Text)
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// chunkLines is how many lines of a page go in one call. A dense page in one
// go overflows a small model's context.
const chunkLines = 20

// chunkText splits a page into calls, repeating its column headings.
func chunkText(t string) []string {
	lines := strings.Split(strings.TrimRight(t, "\n"), "\n")
	header := ""
	for _, l := range lines {
		if strings.Contains(strings.ToLower(l), "balance") && !strings.ContainsAny(l, "0123456789") {
			header = l
			break
		}
	}
	var out []string
	for i := 0; i < len(lines); i += chunkLines {
		c := strings.Join(lines[i:min(i+chunkLines, len(lines))], "\n")
		if i > 0 && header != "" {
			c = header + "\n" + c
		}
		out = append(out, c)
	}
	return out
}

// textPrompts returns the prompts for the chosen pages, and the page each is
// from, if every page has real text. It returns nil if any needs reading as
// an image.
func textPrompts(raw []byte, chosen []int) (out []*assist.Prompt, from []int) {
	pages, err := pdf.TextPages(raw)
	if err != nil {
		return nil, nil
	}
	for _, n := range chosen {
		if n > len(pages) {
			return nil, nil
		}
		t := pageText(pages[n-1])
		if len(strings.Join(strings.Fields(t), "")) < minTextPage {
			return nil, nil
		}
		for _, c := range chunkText(t) {
			out, from = append(out, assist.StatementTextPrompt(n, c)), append(from, n)
		}
	}
	return out, from
}

// signsFromBalances sets each amount's sign from the running balance where
// the statement shows one: if the balance moved by exactly the amount, the
// direction it moved is the answer, whatever the model said. It returns how
// many amounts it turned round and how many rows fit neither way.
func signsFromBalances(amounts []int64, balances []*int64) (flipped, unmatched int) {
	abs := func(v int64) int64 { return max(v, -v) }
	// Statements run oldest first or newest first; take the order that fits.
	fits := func(step int) int {
		n := 0
		for i := range amounts {
			j := i - step
			if j >= 0 && j < len(amounts) && balances[i] != nil && balances[j] != nil && abs(*balances[i]-*balances[j]) == abs(amounts[i]) {
				n++
			}
		}
		return n
	}
	step := 1
	if fits(-1) > fits(1) {
		step = -1
	}
	for i := range amounts {
		j := i - step
		if j < 0 || j >= len(amounts) || balances[i] == nil || balances[j] == nil {
			continue
		}
		moved := *balances[i] - *balances[j]
		switch {
		case moved == amounts[i]:
		case moved == -amounts[i]:
			amounts[i] = moved
			flipped++
		default:
			unmatched++
		}
	}
	return flipped, unmatched
}

// readTextPages asks the model about each page in turn and merges the replies
// into the one object checkExtraction expects. A page that fails is reported
// and the others are still read.
func (a *App) readTextPages(ctx context.Context, e *Extraction) (string, error) {
	merged := map[string]any{}
	rows, unreadable := []any{}, []any{}
	answered := 0
	var lastErr error
	for i, p := range e.pagePrompts {
		n := e.promptPages[i]
		fail := func(why string) {
			unreadable = append(unreadable, map[string]any{"page": n, "note": "this page (" + why + ")"})
		}
		reply, err := a.callModel(ctx, purposeExtractStatement, p, e.FileSHA256, nil)
		if err != nil {
			if errors.Is(err, errNotSent) || ctx.Err() != nil {
				return "", err
			}
			lastErr = err
			fail(err.Error())
			continue
		}
		answered++
		obj, err := llm.ExtractJSON(reply)
		var r map[string]any
		if err == nil {
			dec := json.NewDecoder(strings.NewReader(obj))
			dec.UseNumber()
			err = dec.Decode(&r)
		}
		if err != nil {
			fail("the model's reply was not usable")
			continue
		}
		for _, k := range []string{"institution", "currency", "opening_balance"} {
			if v := r[k]; v != nil && v != "" && merged[k] == nil {
				merged[k] = v
			}
		}
		if v := r["closing_balance"]; v != nil && v != "" {
			merged["closing_balance"] = v
		}
		if rs, ok := r["rows"].([]any); ok {
			for _, x := range rs {
				if m, ok := x.(map[string]any); ok {
					m["page"] = n // taxfold knows the page; the model need not
				}
				rows = append(rows, x)
			}
		}
		if us, ok := r["unreadable"].([]any); ok {
			unreadable = append(unreadable, us...)
		}
	}
	if answered == 0 && lastErr != nil {
		return "", lastErr
	}
	merged["rows"], merged["unreadable"] = rows, unreadable
	b, err := json.Marshal(merged)
	return string(b), err
}

func combinedPrompt(ps []*assist.Prompt) *assist.Prompt {
	c := &assist.Prompt{System: ps[0].System, Rows: len(ps)}
	var users []string
	h := sha256.New()
	for _, p := range ps {
		users = append(users, p.User)
		c.Redacted += p.Redacted
		h.Write([]byte(p.SHA256))
	}
	c.User = strings.Join(users, "\n\n")
	c.SHA256 = hex.EncodeToString(h.Sum(nil))
	return c
}
