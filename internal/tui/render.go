package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/CathalByrneGit/taxfold/internal/juris/ie"
	"go.kenn.io/kit/tui/helplayout"
	"go.kenn.io/kit/tui/helprender"
	"go.kenn.io/kit/tui/screen"
	"go.kenn.io/kit/tui/splitlayout"
	"go.kenn.io/kit/tui/termtext"
)

// split is taxfold's pane sizing: the list takes what the detail pane leaves.
var split = splitlayout.Config{ListMinWidth: 70, ListMaxWidth: 130, DetailReservedWidth: 56, DetailMinWidth: 44, MinBodyHeight: 8}

// View renders the screen.
func (m *Model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	v.WindowTitle = fmt.Sprintf("taxfold · %d", m.year)
	return v
}

func (m *Model) render() string {
	w, h := max(m.width, 40), max(m.height, 12)
	footer := m.footer(w)
	footerLines := strings.Count(footer, "\n") + 1
	var body string
	if splitlayout.PickLayout(w, h) == splitlayout.Split {
		g := split.Geometry(w, h, footerLines)
		list := m.listPane(g.ListInnerW, g.ListInnerH)
		detail := m.detailPane(g.DetailInnerW, g.DetailInnerH)
		body = lipgloss.JoinHorizontal(lipgloss.Top,
			splitlayout.PaneStyle(m.st.p.accent, g.ListOuterW, g.BodyH).Render(list),
			splitlayout.PaneStyle(m.st.p.border, g.DetailOuterW, g.BodyH).Render(detail))
	} else {
		bodyH := max(h-2-footerLines, 8)
		listH := max(bodyH*3/5, 5)
		detailH := bodyH - listH
		body = lipgloss.JoinVertical(lipgloss.Left,
			splitlayout.PaneStyle(m.st.p.accent, w, listH).Render(m.listPane(w-2, listH-2)),
			splitlayout.PaneStyle(m.st.p.border, w, detailH).Render(m.detailPane(w-2, detailH-2)))
	}
	out := strings.Join([]string{m.titleBand(w), body, m.infoBand(w), footer}, "\n")
	if m.help {
		out = screen.OverlayCentered(out, m.helpPanel(w), w, h)
	}
	return out
}

// titleBand: product, year, the numbered views and the queue count.
func (m *Model) titleBand(w int) string {
	parts := []string{m.st.title.Render(" taxfold "), m.st.bold.Render(fmt.Sprintf("Tax year %d", m.year)) + m.st.muted.Render(" [ ]  ")}
	for v := range nViews {
		label := fmt.Sprintf("%d %s", v+1, viewNames[v])
		if v == m.view {
			parts = append(parts, m.st.tabOn.Render(label))
		} else {
			parts = append(parts, m.st.tab.Render(label))
		}
	}
	left := strings.Join(parts, "  ")
	right := m.st.muted.Render("nothing queued ")
	if n := len(m.review.Rows); n > 0 {
		right = m.st.accent.Render(fmt.Sprintf("%d queued · A applies ", n))
	}
	return fit(left, right, w)
}

// infoBand: a prompt, the last action's result, or the notice every output carries.
func (m *Model) infoBand(w int) string {
	switch {
	case m.confirm == "apply":
		return m.st.warn.Render(termtext.Truncate(fmt.Sprintf(" Apply %d queued change(s)? Records get a new version; earlier ones are kept.  y apply · any other key cancels", len(m.review.Rows)), w, "…"))
	case m.confirm == "discard":
		return m.st.warn.Render(termtext.Truncate(fmt.Sprintf(" Discard all %d queued change(s)?  y discard · any other key cancels", len(m.review.Rows)), w, "…"))
	case m.searching:
		return m.st.accent.Render(" Search: ") + m.search + m.st.accent.Render("▏") + m.st.muted.Render("  enter keep · esc clear")
	}
	notice := m.st.muted.Render(ie.Notice + " ")
	if m.status == "" {
		return fit("", notice, w)
	}
	st := m.st.info
	if m.statusErr {
		st = m.st.infoErr
	}
	left := st.Render(" " + termtext.Truncate(m.status, max(w-termtext.DisplayWidth(ie.Notice)-4, 20), "…"))
	return fit(left, notice, w)
}

// fit puts left and right on one line of width w, dropping right if it does not fit.
func fit(left, right string, w int) string {
	gap := w - screen.Width(left) - screen.Width(right)
	if gap < 1 {
		return screen.Truncate(left, w)
	}
	return left + strings.Repeat(" ", gap) + right
}

func (m *Model) listPane(w, h int) string {
	t := m.table(m.view)
	lines := []string{m.st.heading.Render(termtext.Truncate(m.paneTitle(), w, "…"))}
	for _, p := range t.pre {
		st := m.st.info
		if strings.HasPrefix(p, "! ") {
			st = m.st.warn
		}
		for _, l := range termtext.Wrap(p, w) {
			lines = append(lines, st.Render(l))
		}
	}
	if len(t.pre) > 0 {
		lines = append(lines, "")
	}
	widths := colWidths(t.cols, w)
	if hasTitles(t.cols) {
		cells := make([]string, len(t.cols))
		for i, c := range t.cols {
			cells[i] = pad(c.title, widths[i], c.right)
		}
		lines = append(lines, m.st.muted.Render(" "+strings.Join(cells, " ")))
	}
	if len(t.rows) == 0 {
		for _, l := range termtext.Wrap(t.empty, w-1) {
			lines = append(lines, m.st.muted.Render(" "+l))
		}
		return box(lines, w, h)
	}
	visible := max(h-len(lines), 1)
	cur := m.cur[m.view]
	top := min(m.top[m.view], cur)
	if cur >= top+visible {
		top = cur - visible + 1
	}
	m.top[m.view] = top
	for i := top; i < len(t.rows) && i < top+visible; i++ {
		lines = append(lines, m.renderRow(t, t.rows[i], widths, w, i == cur))
	}
	return box(lines, w, h)
}

func (m *Model) paneTitle() string {
	title := strings.ToUpper(viewNames[m.view])
	switch m.view {
	case vRecords:
		n := len(m.shownRecords())
		title += fmt.Sprintf(" · %d · %d records", m.year, n)
		if m.onlyUnknown {
			title += " · unclassified only"
		}
		if m.search != "" {
			title += fmt.Sprintf(" · matching %q", m.search)
		}
	case vSummary:
		title += " · every year"
	default:
		title += fmt.Sprintf(" · %d", m.year)
	}
	return title
}

func (m *Model) renderRow(t table, r row, widths []int, w int, selected bool) string {
	if r.header {
		return m.st.heading.Render(termtext.Truncate(" "+strings.Join(r.cells, " "), w, "…"))
	}
	cells := make([]string, len(t.cols))
	for i, c := range t.cols {
		text := ""
		if i < len(r.cells) {
			text = r.cells[i]
		}
		cells[i] = pad(text, widths[i], c.right)
	}
	if selected {
		line := pad("▸"+strings.Join(cells, " "), w, false)
		return m.st.selected.Render(line)
	}
	for i := range cells {
		if i < len(r.tones) {
			cells[i] = m.tone(r.tones[i]).Render(cells[i])
		}
	}
	return " " + strings.Join(cells, " ")
}

func (m *Model) tone(t tone) lipgloss.Style {
	switch t {
	case muted:
		return m.st.muted
	case accent:
		return m.st.accent
	case good:
		return m.st.ok
	case warn:
		return m.st.warn
	case bad:
		return m.st.bad
	}
	return lipgloss.NewStyle()
}

func (m *Model) detailPane(w, h int) string {
	lines := []string{}
	d := m.detail()
	if d == nil {
		d = []string{"Nothing selected."}
	}
	if m.view == vRecords || m.view == vReview {
		// The kind keys go above the source rows: they matter more.
		at := len(d)
		for i, l := range d {
			if l == "# Source" {
				at = i
				break
			}
		}
		keys := []string{"# Queue a kind"}
		var items []string
		for _, kk := range kindKeys {
			items = append(items, m.st.key.Render(kk.key)+" "+m.st.keyDesc.Render(string(kk.kind)))
		}
		keys = append(append(keys, flow(items, w)...), "")
		d = append(append(append([]string{}, d[:at]...), keys...), d[at:]...)
	}
	for _, l := range d {
		if head, ok := strings.CutPrefix(l, "# "); ok {
			lines = append(lines, m.st.heading.Render(termtext.Truncate(head, w, "…")))
			continue
		}
		if l == "" {
			lines = append(lines, "")
			continue
		}
		if strings.Contains(l, "\x1b[") { // already styled and laid out
			lines = append(lines, l)
			continue
		}
		lines = append(lines, termtext.Wrap(l, w)...)
	}
	m.scroll = min(m.scroll, max(len(lines)-h, 0))
	return box(lines[m.scroll:], w, h)
}

// flow lays styled items out in rows of width w.
func flow(items []string, w int) []string {
	var out []string
	line := ""
	for _, it := range items {
		switch {
		case line == "":
			line = it
		case screen.Width(line)+2+screen.Width(it) <= w:
			line += "  " + it
		default:
			out = append(out, line)
			line = it
		}
	}
	if line != "" {
		out = append(out, line)
	}
	return out
}

// helpItems are the footer keys for the current view.
func (m *Model) helpItems() [][]helplayout.HelpItem {
	global := []helplayout.HelpItem{{Key: "1-6", Description: "views"}, {Key: "[ ]", Description: "year"}, {Key: "j/k", Description: "move"}, {Key: "J/K", Description: "scroll detail"}}
	var local []helplayout.HelpItem
	switch m.view {
	case vRecords:
		local = []helplayout.HelpItem{{Key: "t i d …", Description: "queue kind"}, {Key: "x", Description: "drop queued"}, {Key: "a", Description: "unclassified only"}, {Key: "/", Description: "search"}, {Key: "A", Description: "apply all"}}
	case vReview:
		local = []helplayout.HelpItem{{Key: "x", Description: "drop"}, {Key: "A", Description: "apply all"}, {Key: "D", Description: "discard all"}}
	case vChecklist:
		local = []helplayout.HelpItem{{Key: "j/k", Description: "a figure shows its records and rules"}}
	}
	return [][]helplayout.HelpItem{append(local, append(global, helplayout.HelpItem{Key: "?", Description: "help"}, helplayout.HelpItem{Key: "q", Description: "quit"})...)}
}

func (m *Model) helpStyles() helprender.Styles {
	return helprender.Styles{Key: m.st.key, Description: m.st.keyDesc, BorderColor: m.st.p.border}
}

func (m *Model) footer(w int) string {
	rows := helplayout.ReflowRows(m.helpItems(), w-1, helprender.ColumnGap)
	return " " + strings.ReplaceAll(helprender.RenderHelpTable(rows, m.helpStyles()), "\n", "\n ")
}

// helpPanel is the ? overlay: every key, and what the TUI will never do.
func (m *Model) helpPanel(w int) string {
	rows := [][]helplayout.HelpItem{
		{{Key: "1", Description: "Checklist"}, {Key: "2", Description: "Records"}, {Key: "3", Description: "Review"}},
		{{Key: "4", Description: "Plan"}, {Key: "5", Description: "Year by year"}, {Key: "6", Description: "Checks"}},
		{{Key: "tab", Description: "next view"}, {Key: "[ ]", Description: "earlier/later year"}, {Key: "q", Description: "quit"}},
		{{Key: "j/k ↑/↓", Description: "move"}, {Key: "g/G", Description: "top/bottom"}, {Key: "pgup/pgdn", Description: "page"}},
		{{Key: "J/K", Description: "scroll detail"}, {Key: "esc", Description: "clear message"}, {Key: "?", Description: "this help"}},
		{{Key: "a", Description: "unclassified only"}, {Key: "/", Description: "search records"}, {Key: "x", Description: "drop queued change"}},
		{{Key: "A", Description: "apply queue (asks first)"}, {Key: "D", Description: "discard queue (asks first)"}},
	}
	for i := 0; i < len(kindKeys); i += 3 {
		var r []helplayout.HelpItem
		for _, kk := range kindKeys[i:min(i+3, len(kindKeys))] {
			r = append(r, helplayout.HelpItem{Key: kk.key, Description: string(kk.kind)})
		}
		rows = append(rows, r)
	}
	inner := min(w-6, 96)
	table := helprender.RenderHelpTable(helplayout.ReflowRows(rows, inner, helprender.ColumnGap), m.helpStyles())
	text := strings.Join([]string{
		m.st.title.Render("taxfold keys"), "", table, "",
		m.st.muted.Render(termtext.Truncate("Kind keys queue a change; nothing applies until A and y.", inner, "…")),
		m.st.muted.Render(termtext.Truncate("Settings, values and imports: the web app (taxfold serve) or the CLI.", inner, "…")),
		m.st.muted.Render("Press any key to close."),
	}, "\n")
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(m.st.p.accent).Padding(0, 1).Render(text)
}

func hasTitles(cols []col) bool {
	for _, c := range cols {
		if c.title != "" {
			return true
		}
	}
	return false
}

// colWidths gives fixed columns their width and flex columns the rest
// (one leading space for the cursor, one space between columns).
func colWidths(cols []col, w int) []int {
	out := make([]int, len(cols))
	fixed, flex := 1+len(cols)-1, 0
	for i, c := range cols {
		if c.flex {
			flex++
			continue
		}
		out[i] = c.width
		fixed += c.width
	}
	if flex > 0 {
		each := max((w-fixed)/flex, 8)
		for i, c := range cols {
			if c.flex {
				out[i] = each
			}
		}
	}
	return out
}

// pad truncates or pads plain text to exactly w cells.
func pad(s string, w int, right bool) string {
	if w <= 0 {
		return ""
	}
	s = termtext.Truncate(s, w, "…")
	gap := strings.Repeat(" ", max(w-termtext.DisplayWidth(s), 0))
	if right {
		return gap + s
	}
	return s + gap
}

// box clips lines to w cells and pads to exactly h lines.
func box(lines []string, w, h int) string {
	out := make([]string, 0, h)
	for _, l := range lines {
		if len(out) == h {
			break
		}
		out = append(out, screen.Truncate(l, w))
	}
	for len(out) < h {
		out = append(out, "")
	}
	return strings.Join(out, "\n")
}
