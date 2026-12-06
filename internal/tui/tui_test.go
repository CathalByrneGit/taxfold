package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/CathalByrneGit/taxfold/internal/app"
	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/money"
	"go.kenn.io/kit/tui/screen"
	"go.kenn.io/kit/tui/termtext"
)

// setup opens a profile with synthetic fixtures (AGENTS.md: synthetic data only).
func setup(t *testing.T, files ...string) *app.App {
	t.Helper()
	a, err := app.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	for _, f := range files {
		raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", f))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := a.Import(f, raw, ""); err != nil {
			t.Fatalf("import %s: %v", f, err)
		}
	}
	return a
}

func press(m *Model, keys ...string) {
	for _, k := range keys {
		var msg tea.KeyPressMsg
		switch k {
		case "enter":
			msg = tea.KeyPressMsg{Code: tea.KeyEnter}
		case "esc":
			msg = tea.KeyPressMsg{Code: tea.KeyEscape}
		case "tab":
			msg = tea.KeyPressMsg{Code: tea.KeyTab}
		default:
			r := []rune(k)[0]
			msg = tea.KeyPressMsg{Code: r, Text: k}
		}
		m.Update(msg)
	}
}

// screenText renders and strips styling, checking the geometry on the way.
func screenText(t *testing.T, m *Model, w, h int) string {
	t.Helper()
	m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	out := m.View().Content
	lines := strings.Split(out, "\n")
	if len(lines) > h {
		t.Errorf("%dx%d: %d lines, more than the terminal", w, h, len(lines))
	}
	for i, l := range lines {
		if cw := screen.Width(l); cw > w {
			t.Errorf("%dx%d line %d is %d cells wide: %q", w, h, i, cw, termtext.StripANSI(l))
		}
	}
	return termtext.StripANSI(out)
}

func TestEveryViewRenders(t *testing.T) {
	a := setup(t, "aib_2026.csv", "revolut_trading_2026.csv", "trades_2026.csv", "raisin_2026.csv")
	m := New(a, 2026)
	want := map[view][]string{
		vChecklist: {"What you need to do", "File your 2026 CGT return", "Needs your decision", "Figures", "Chargeable gains"},
		vRecords:   {"RECORDS · 2026", "Description", "Queue a kind", "t transfer"},
		vReview:    {"Nothing queued"},
		vPlan:      {"Tax-free room for further gains in 2026", "Holdings as of"},
		vSummary:   {"YEAR BY YEAR", "2026", "Interest"},
		vChecks:    {"CHECKS · 2026", "Accounts", "Documents to keep"},
	}
	small := map[view][]string{vChecklist: {"What you need to do"}, vRecords: {"RECORDS · 2026", "Queue a kind"}, vReview: {"Nothing queued"},
		vPlan: {"PLAN · 2026"}, vSummary: {"YEAR BY YEAR"}, vChecks: {"CHECKS · 2026"}}
	for _, size := range [][2]int{{160, 44}, {100, 30}} { // split and stacked layouts
		for v := range nViews {
			press(m, string(rune('1'+v)))
			s := screenText(t, m, size[0], size[1])
			expect := want[v]
			if size[0] < 140 {
				expect = small[v]
			}
			for _, w := range expect {
				if !strings.Contains(s, w) {
					t.Errorf("%s at %dx%d: missing %q in\n%s", viewNames[v], size[0], size[1], w, s)
				}
			}
			if !strings.Contains(s, "Not tax advice") {
				t.Errorf("%s: the notice must be on screen", viewNames[v])
			}
		}
	}
}

func TestChecklistExplainsFigure(t *testing.T) {
	m := New(setup(t, "aib_2026.csv", "trades_2026.csv"), 2026)
	rows := m.table(vChecklist).rows
	for i, r := range rows {
		if r.id == "fig:cgt.gains" {
			m.cur[vChecklist] = i
		}
	}
	s := screenText(t, m, 160, 44)
	for _, w := range []string{"Chargeable gains", "Rules", "ID: cgt.gains"} {
		if !strings.Contains(s, w) {
			t.Errorf("figure detail missing %q:\n%s", w, s)
		}
	}
}

func TestQueueDropAndApply(t *testing.T) {
	a := setup(t, "raisin_2026.csv", "revolut_2026.csv")
	m := New(a, 2026)
	press(m, "2", "a") // Records, unclassified only
	unknown := m.shownRecords()
	if len(unknown) < 2 {
		t.Fatalf("fixture needs two unclassified records, has %d", len(unknown))
	}
	first, second := unknown[0], unknown[1]

	press(m, "o") // queue other_income for the first; the list moves up
	if q := a.S.Queue(); len(q) != 1 || q[0].RecordID != first.ID || q[0].To != model.KindOtherIncome {
		t.Fatalf("queue after o = %+v", q)
	}
	if r, _ := a.S.Record(first.ID); r.Kind != model.KindUnknown {
		t.Fatal("queuing must not change the record")
	}
	if sel, _ := m.selected(); sel.id != second.ID {
		t.Fatalf("cursor on %s, want the next unclassified record %s", sel.id, second.ID)
	}

	press(m, "a", "g") // every record, back to the top: find the queued one and drop it
	for i, r := range m.table(vRecords).rows {
		if r.id == first.ID {
			m.cur[vRecords] = i
		}
	}
	if s := screenText(t, m, 160, 44); !strings.Contains(s, "→ other_income") || !strings.Contains(s, "1 queued") {
		t.Errorf("queued change not shown:\n%s", s)
	}
	press(m, "x")
	if q := a.S.Queue(); len(q) != 0 {
		t.Fatalf("queue after x = %+v", q)
	}

	press(m, "i")      // queue interest on the same record again
	press(m, "A", "n") // asked, then cancelled
	if len(a.S.Queue()) != 1 || m.status != "Nothing changed." {
		t.Fatalf("cancel: queue %d, status %q", len(a.S.Queue()), m.status)
	}
	press(m, "A")
	if s := screenText(t, m, 160, 44); !strings.Contains(s, "Apply 1 queued change(s)?") {
		t.Errorf("no confirmation prompt:\n%s", s)
	}
	press(m, "y")
	r, _ := a.S.Record(first.ID)
	if r.Kind != model.KindInterest || r.KindBy != "user" || r.Version != 2 || len(a.S.Queue()) != 0 {
		t.Fatalf("after apply: %+v, queue %d", r, len(a.S.Queue()))
	}
}

func TestReviewDropAndDiscard(t *testing.T) {
	a := setup(t, "aib_2026.csv")
	recs := a.S.Records()
	for _, r := range recs[:3] {
		if err := a.QueueKind(r.ID, "other_income"); err != nil {
			t.Fatal(err)
		}
	}
	m := New(a, 2026)
	press(m, "3", "j", "x") // drop the second
	if q := a.S.Queue(); len(q) != 2 || q[0].RecordID != recs[0].ID || q[1].RecordID != recs[2].ID {
		t.Fatalf("after drop: %+v", q)
	}
	press(m, "D", "y")
	if len(a.S.Queue()) != 0 {
		t.Fatal("discard did not empty the queue")
	}
	for _, r := range recs[:3] {
		if got, _ := a.S.Record(r.ID); got.Kind != r.Kind || got.Version != r.Version {
			t.Fatalf("discard changed %s", r.ID)
		}
	}
}

func TestSearchAndYearsAndHelp(t *testing.T) {
	a := setup(t, "aib_2026.csv")
	m := New(a, 2026)
	press(m, "2", "/")
	for _, r := range "zzz-no-match" {
		press(m, string(r))
	}
	press(m, "enter")
	if s := screenText(t, m, 160, 44); !strings.Contains(s, `No records match "zzz-no-match"`) {
		t.Errorf("search:\n%s", s)
	}
	press(m, "/", "esc")
	if m.search != "" || len(m.shownRecords()) != len(m.recs.Records) {
		t.Fatal("esc must clear the search")
	}
	press(m, "]")
	if m.year != 2026 || !strings.Contains(m.status, "No later year") {
		t.Errorf("year %d, status %q", m.year, m.status)
	}
	press(m, "?")
	if s := screenText(t, m, 160, 44); !strings.Contains(s, "taxfold keys") || !strings.Contains(s, "dividend_irish") {
		t.Errorf("help overlay:\n%s", s)
	}
	press(m, "j") // any key closes help without acting
	if m.help {
		t.Fatal("help still open")
	}
	if cmd := m.key("q"); cmd == nil {
		t.Fatal("q must quit")
	}
}

// Statement text is untrusted: escape sequences must never reach the terminal.
func TestDescriptionsAreSanitized(t *testing.T) {
	m := New(setup(t), 0)
	m.recs = app.RecordsView{Records: []model.Record{{ID: "x-1", Date: "2026-01-02", Institution: "Bank", Description: "evil\x1b]0;pwned\x07\x1b[31mred", Amount: money.New(100, "EUR"), Kind: model.KindUnknown}}, Queued: map[string]model.Kind{}}
	m.view = vRecords
	m.Update(tea.WindowSizeMsg{Width: 160, Height: 44})
	out := m.View().Content
	if strings.Contains(out, "pwned\x07") || strings.Contains(out, "\x1b]0;") {
		t.Fatalf("an escape sequence from a statement reached the screen: %q", out)
	}
}

func TestEUR(t *testing.T) {
	for _, c := range []struct {
		minor int64
		cur   string
		want  string
	}{{0, "EUR", "€0.00"}, {5, "EUR", "€0.05"}, {123456, "EUR", "€1,234.56"}, {-100000000, "EUR", "−€1,000,000.00"}, {340, "USD", "USD 3.40"}} {
		if got := eur(money.New(c.minor, c.cur)); got != c.want {
			t.Errorf("eur(%d %s) = %q, want %q", c.minor, c.cur, got, c.want)
		}
	}
}
