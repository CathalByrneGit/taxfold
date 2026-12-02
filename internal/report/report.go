// Package report renders a computed result for people (Markdown) and agents (JSON).
package report

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/CathalByrneGit/taxfold/internal/juris/ie"
	"github.com/CathalByrneGit/taxfold/internal/model"
)

// JSON writes the result with a stable schema.
func JSON(w io.Writer, r *ie.Result) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(r)
}

// Markdown writes a readable checklist and figures.
func Markdown(w io.Writer, r *ie.Result) error {
	var b strings.Builder
	fmt.Fprintf(&b, "# Tax year %d (Ireland)\n\n> %s\n\n", r.Year, r.Notice)

	b.WriteString("## What you need to do\n\n")
	for _, t := range r.Tasks {
		due := ""
		if t.Due != "" {
			due = " (by " + t.Due + ")"
		}
		fmt.Fprintf(&b, "- [ ] **%s**%s", t.Title, due)
		if t.Detail != "" {
			fmt.Fprintf(&b, ". %s", t.Detail)
		}
		b.WriteString("\n")
	}

	if len(r.Flags) > 0 {
		b.WriteString("\n## Needs your decision\n\n")
		for _, f := range r.Flags {
			fmt.Fprintf(&b, "- %s", f.Message)
			if n := len(f.Refs); n > 0 {
				fmt.Fprintf(&b, " (%d item%s)", n, plural(n))
			}
			b.WriteString("\n")
		}
	}

	if len(r.Figures) > 0 {
		b.WriteString("\n## Figures\n\n| Figure | Form | Amount | ID |\n|---|---|---:|---|\n")
		for _, f := range r.Figures {
			fmt.Fprintf(&b, "| %s | %s | %s | `%s` |\n", f.Label, dash(f.Form), f.Amount, f.ID)
		}
		b.WriteString("\nRun `taxfold explain <ID>` to see the records and rules behind a figure.\n")
	}

	if len(r.Disposals) > 0 {
		b.WriteString("\n## Disposals (FIFO)\n\n| Date | Asset | Quantity | Proceeds | Cost | Gain |\n|---|---|---:|---:|---:|---:|\n")
		for _, d := range r.Disposals {
			fmt.Fprintf(&b, "| %s | %s | %s | %s | %s | %s |\n", d.Date, d.Asset, Qty(d.Qty), d.Proceeds, d.Cost, d.Gain)
		}
	}

	if len(r.FundDisposals) > 0 {
		b.WriteString("\n## Fund and ETF sales (exit tax)\n\n| Date | Fund | ISIN | Units | Proceeds | Cost | Gain |\n|---|---|---|---:|---:|---:|---:|\n")
		for _, d := range r.FundDisposals {
			fmt.Fprintf(&b, "| %s | %s | %s | %s | %s | %s | %s |\n", d.Date, d.Asset, dash(d.ISIN), Qty(d.Qty), d.Proceeds, d.Cost, d.Gain)
		}
	}
	if len(r.DeemedDisposals) > 0 {
		b.WriteString("\n## 8-year deemed disposals\n\n| Anniversary | Fund | Bought | Units held | Cost |\n|---|---|---|---:|---:|\n")
		for _, d := range r.DeemedDisposals {
			fmt.Fprintf(&b, "| %s | %s | %s | %s | %s |\n", d.Date, d.Asset, d.Bought, Qty(d.Qty), d.Cost)
		}
	}

	b.WriteString("\n## Rules used\n\n")
	for _, v := range r.Rules {
		if v.ID == "" {
			continue
		}
		if strings.HasPrefix(v.Source, "https://") {
			fmt.Fprintf(&b, "- `%s` %s: %s ([source](%s))\n", v.ID, v.Label, Value(v), v.Source)
		} else {
			fmt.Fprintf(&b, "- `%s` %s: %s (%s)\n", v.ID, v.Label, Value(v), v.Source)
		}
	}
	fmt.Fprintf(&b, "\n_%s_\n", ie.LoanLossNote)
	_, err := io.WriteString(w, b.String())
	return err
}

// Value formats a rule value for display.
func Value(v ie.Value) string {
	switch v.Unit {
	case "bps":
		if v.Value%100 == 0 {
			return fmt.Sprintf("%d%%", v.Value/100)
		}
		return fmt.Sprintf("%d.%02d%%", v.Value/100, v.Value%100)
	case "ppm":
		s := fmt.Sprintf("%d.%04d", v.Value/10000, v.Value%10000)
		return strings.TrimSuffix(strings.TrimRight(s, "0"), ".") + "%"
	case "days":
		return fmt.Sprintf("%d days", v.Value)
	case "trades":
		return fmt.Sprintf("%d trades", v.Value)
	case "payments":
		return fmt.Sprintf("%d payments", v.Value)
	case "entries":
		return fmt.Sprintf("%d entries", v.Value)
	default:
		return fmt.Sprintf("€%d.%02d", v.Value/100, v.Value%100)
	}
}

// Qty formats a fixed-point quantity, trimming trailing zeros.
func Qty(q int64) string {
	s := fmt.Sprintf("%d.%08d", q/model.QtyScale, q%model.QtyScale)
	s = strings.TrimRight(s, "0")
	return strings.TrimSuffix(s, ".")
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
