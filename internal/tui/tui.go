// Package tui is `taxfold tui`: a keyboard interface over the same
// internal/app functions as the CLI, the web app and the MCP server
// (AGENTS.md #10). Layout and help come from kenn-io's kit (tui/splitlayout,
// tui/helplayout, tui/helprender, tui/screen), as in the other kenn-io apps.
//
// Like moneyflow, classification is fast and deliberate: one key queues a
// kind for the selected record and moves on; nothing changes until the
// person presses A and confirms (AGENTS.md #6).
package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/CathalByrneGit/taxfold/internal/app"
	"github.com/CathalByrneGit/taxfold/internal/checks"
	"github.com/CathalByrneGit/taxfold/internal/juris/ie"
	"github.com/CathalByrneGit/taxfold/internal/model"
)

// Model is the whole TUI state. It reads through internal/app only.
type Model struct {
	a     *app.App
	year  int
	years []int
	view  view

	width, height int
	st            styles

	// Data for the current year, reloaded after every change.
	report     *ie.Result
	reportErr  error
	recs       app.RecordsView
	review     app.ReviewView
	plan       *app.Plan
	planErr    error
	summary    *app.Summary
	summaryErr error
	checks     checks.Result
	docs       *app.Documents
	files      map[string]string // file hash -> name
	explained  map[string]*app.Explanation

	cur, top    [nViews]int // cursor and first visible row per view
	scroll      int         // detail pane scroll
	onlyUnknown bool        // Records: unclassified and not queued only
	search      string      // Records: search text
	searching   bool        // typing a search
	confirm     string      // "apply" or "discard" awaiting y
	help        bool        // the help overlay is open
	status      string
	statusErr   bool
}

// New loads a profile's data for year (0: the latest year with data).
func New(a *app.App, year int) *Model {
	m := &Model{a: a, years: a.Years(), width: 120, height: 36, st: newStyles(true)}
	m.year = year
	if m.year == 0 {
		m.year = m.years[0]
	}
	m.load()
	return m
}

// Run starts the TUI on the terminal until the person quits.
func Run(a *app.App, year int) error {
	_, err := tea.NewProgram(New(a, year)).Run()
	return err
}

// load reads everything the views show for the current year.
func (m *Model) load() {
	m.years = m.a.Years()
	m.report, m.reportErr = m.a.Report(m.year)
	m.recs = m.a.RecordsView(m.year, "")
	m.review = m.a.ReviewView(m.year)
	m.plan, m.planErr = m.a.Plan(m.year)
	m.summary, m.summaryErr = m.a.Summary()
	m.checks = m.a.Checks(m.year)
	m.docs = m.a.Documents(m.year)
	m.files = map[string]string{}
	for _, f := range m.a.S.Files() {
		m.files[f.Hash] = f.Name
	}
	m.explained = map[string]*app.Explanation{}
	for v := range nViews {
		m.clamp(v)
	}
}

func (m *Model) explain(id string) (*app.Explanation, error) {
	if e := m.explained[id]; e != nil {
		return e, nil
	}
	e, err := m.a.Explain(m.year, id)
	if err != nil {
		return nil, err
	}
	m.explained[id] = e
	return e, nil
}

// Init asks the terminal for its background so the palette matches it.
func (m *Model) Init() tea.Cmd { return tea.RequestBackgroundColor }

// Update handles one message.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tea.BackgroundColorMsg:
		m.st = newStyles(msg.IsDark())
	case tea.KeyPressMsg:
		return m, m.key(msg.String())
	}
	return m, nil
}

func (m *Model) say(format string, args ...any) {
	m.status, m.statusErr = fmt.Sprintf(format, args...), false
}

func (m *Model) fail(err error) { m.status, m.statusErr = err.Error(), true }

// key handles one key press; it returns tea.Quit to leave.
func (m *Model) key(k string) tea.Cmd {
	if m.searching {
		m.searchKey(k)
		return nil
	}
	if m.confirm != "" {
		m.confirmKey(k)
		return nil
	}
	if m.help {
		m.help = false
		return nil
	}
	switch k {
	case "q", "ctrl+c":
		return tea.Quit
	case "?":
		m.help = true
	case "1", "2", "3", "4", "5", "6":
		m.setView(view(k[0] - '1'))
	case "tab":
		m.setView((m.view + 1) % nViews)
	case "shift+tab":
		m.setView((m.view + nViews - 1) % nViews)
	case "[", "]":
		m.changeYear(k == "[")
	case "j", "down":
		m.move(1)
	case "k", "up":
		m.move(-1)
	case "pgdown", "ctrl+d":
		m.move(m.pageRows())
	case "pgup", "ctrl+u":
		m.move(-m.pageRows())
	case "g", "home":
		m.move(-1 << 30)
	case "G", "end":
		m.move(1 << 30)
	case "J":
		m.scroll++
	case "K":
		m.scroll = max(0, m.scroll-1)
	case "A":
		if len(m.review.Rows) == 0 {
			m.say("Nothing queued to apply.")
		} else {
			m.confirm = "apply"
		}
	case "esc":
		m.status = ""
	default:
		m.viewKey(k)
	}
	return nil
}

// viewKey handles keys that belong to one view.
func (m *Model) viewKey(k string) {
	switch m.view {
	case vRecords:
		switch k {
		case "a":
			m.onlyUnknown = !m.onlyUnknown
			m.cur[vRecords], m.top[vRecords] = 0, 0
			m.clamp(vRecords)
			if m.onlyUnknown {
				m.say("Showing only records that are unclassified and not queued.")
			} else {
				m.say("Showing every record.")
			}
		case "/":
			m.searching = true
		case "x", "backspace":
			m.drop()
		default:
			if kind, ok := kindForKey(k); ok {
				m.queue(kind)
			}
		}
	case vReview:
		switch k {
		case "x", "backspace":
			m.drop()
		case "D":
			if len(m.review.Rows) > 0 {
				m.confirm = "discard"
			}
		}
	}
}

// queue queues kind for the selected record and moves to the next one.
func (m *Model) queue(kind model.Kind) {
	r, ok := m.selected()
	if !ok {
		return
	}
	if err := m.a.QueueKind(r.id, string(kind)); err != nil {
		m.fail(err)
		return
	}
	name := r.cells[2]
	m.load()
	m.say("Queued %s → %s. %d change(s) waiting: A applies them.", name, kind, len(m.review.Rows))
	if !m.onlyUnknown {
		m.move(1) // in the unclassified-only list the row leaves and the next moves up
	}
}

// drop removes the selected record's queued change.
func (m *Model) drop() {
	r, ok := m.selected()
	if !ok {
		return
	}
	if err := m.a.Unqueue(r.id); err != nil {
		m.fail(err)
		return
	}
	m.load()
	m.say("Dropped the queued change; the record keeps its kind.")
}

func (m *Model) confirmKey(k string) {
	what := m.confirm
	m.confirm = ""
	if k != "y" && k != "Y" {
		m.say("Nothing changed.")
		return
	}
	switch what {
	case "apply":
		n, err := m.a.S.ApplyQueue()
		if err != nil {
			m.fail(err)
			return
		}
		m.load()
		m.say("Applied %d change(s). Earlier versions are kept.", n)
	case "discard":
		if err := m.a.S.DiscardQueue(); err != nil {
			m.fail(err)
			return
		}
		m.load()
		m.say("Discarded the queued changes.")
	}
}

func (m *Model) searchKey(k string) {
	switch k {
	case "enter":
		m.searching = false
	case "esc":
		m.searching, m.search = false, ""
	case "backspace":
		if r := []rune(m.search); len(r) > 0 {
			m.search = string(r[:len(r)-1])
		}
	case "space":
		m.search += " "
	default:
		if len([]rune(k)) == 1 {
			m.search += k
		}
	}
	m.cur[vRecords], m.top[vRecords] = 0, 0
	m.clamp(vRecords)
}

func (m *Model) setView(v view) {
	m.view, m.scroll, m.search, m.searching = v, 0, "", false
	m.clamp(v)
}

func (m *Model) changeYear(earlier bool) {
	// years are newest first
	for i, y := range m.years {
		if y != m.year {
			continue
		}
		switch {
		case earlier && i+1 < len(m.years):
			m.year = m.years[i+1]
		case !earlier && i > 0:
			m.year = m.years[i-1]
		default:
			m.say("No %s year with data.", map[bool]string{true: "earlier", false: "later"}[earlier])
			return
		}
		m.cur, m.top, m.scroll = [nViews]int{}, [nViews]int{}, 0
		m.load()
		m.say("Tax year %d.", m.year)
		return
	}
}

// move moves the cursor by n rows, skipping section headers.
func (m *Model) move(n int) {
	rows := m.table(m.view).rows
	if len(rows) == 0 {
		return
	}
	c := min(max(m.cur[m.view]+n, 0), len(rows)-1)
	step := 1
	if n < 0 {
		step = -1
	}
	for c >= 0 && c < len(rows) && rows[c].header {
		c += step
	}
	if c < 0 || c >= len(rows) { // ran off the end: search the other way
		c = min(max(c, 0), len(rows)-1)
		for c >= 0 && c < len(rows) && rows[c].header {
			c -= step
		}
	}
	if c >= 0 && c < len(rows) {
		m.cur[m.view] = c
	}
	m.scroll = 0
}

// clamp keeps a view's cursor on a selectable row after its rows changed.
func (m *Model) clamp(v view) {
	rows := m.table(v).rows
	if len(rows) == 0 {
		m.cur[v], m.top[v] = 0, 0
		return
	}
	saved := m.view
	m.view = v
	m.cur[v] = min(m.cur[v], len(rows)-1)
	m.move(0)
	m.view = saved
}

// pageRows is about one screen of list rows.
func (m *Model) pageRows() int { return max(m.height-12, 5) }

// selected is the row under the cursor, if any.
func (m *Model) selected() (row, bool) {
	rows := m.table(m.view).rows
	c := m.cur[m.view]
	if c < 0 || c >= len(rows) || rows[c].header {
		return row{}, false
	}
	return rows[c], true
}

// detail is the selected row's detail lines.
func (m *Model) detail() []string {
	r, ok := m.selected()
	if !ok {
		return nil
	}
	if id, isFig := strings.CutPrefix(r.id, "fig:"); isFig && m.view == vChecklist {
		return m.figureDetail(id)
	}
	return r.detail
}
