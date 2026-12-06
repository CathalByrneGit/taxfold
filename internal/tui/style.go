package tui

import (
	"fmt"
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/CathalByrneGit/taxfold/internal/money"
)

// palette is kit-ui's brand palette (frontend/vendor/kit-ui/src/lib/brand.css),
// light and dark, so the TUI looks like the web app.
type palette struct {
	text, secondary, muted, border, accent, green, amber, red, selBg color.Color
}

func newPalette(dark bool) palette {
	ld := lipgloss.LightDark(dark)
	c := func(light, dark string) color.Color { return ld(lipgloss.Color(light), lipgloss.Color(dark)) }
	return palette{
		text:      c("#17191c", "#f7f7f9"),
		secondary: c("#42454c", "#aeb3bf"),
		muted:     c("#5a5d64", "#8d929e"),
		border:    c("#d0d0ca", "#262832"),
		accent:    c("#1d4ed8", "#60a5fa"),
		green:     c("#047454", "#34d399"),
		amber:     c("#a64b08", "#fbbf24"),
		red:       c("#b91c1c", "#f87171"),
		selBg:     c("#ecece8", "#191b22"),
	}
}

// styles derived from the palette.
type styles struct {
	p                                 palette
	title, tab, tabOn, muted, accent  lipgloss.Style
	ok, warn, bad, selected, heading  lipgloss.Style
	key, keyDesc, info, infoErr, bold lipgloss.Style
}

func newStyles(dark bool) styles {
	p := newPalette(dark)
	s := lipgloss.NewStyle
	return styles{
		p:        p,
		title:    s().Bold(true).Foreground(p.accent),
		tab:      s().Foreground(p.muted),
		tabOn:    s().Bold(true).Foreground(p.accent).Underline(true),
		muted:    s().Foreground(p.muted),
		accent:   s().Foreground(p.accent),
		ok:       s().Foreground(p.green),
		warn:     s().Foreground(p.amber),
		bad:      s().Foreground(p.red),
		selected: s().Background(p.selBg).Bold(true),
		heading:  s().Bold(true).Foreground(p.secondary),
		key:      s().Bold(true).Foreground(p.accent),
		keyDesc:  s().Foreground(p.secondary),
		info:     s().Foreground(p.secondary),
		infoErr:  s().Foreground(p.red),
		bold:     s().Bold(true),
	}
}

// eur formats an amount from its integer minor units (AGENTS.md #1):
// "€1,234.56" for euro, "USD 3.40" otherwise, with a minus sign.
func eur(a money.Amount) string {
	m, sign := a.Minor, ""
	if m < 0 {
		m, sign = -m, "−"
	}
	units := fmt.Sprint(m / 100)
	var b strings.Builder
	for i, d := range units {
		if i > 0 && (len(units)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(d)
	}
	n := fmt.Sprintf("%s.%02d", b.String(), m%100)
	if a.Currency == "EUR" || a.Currency == "" {
		return sign + "€" + n
	}
	return sign + a.Currency + " " + n
}
