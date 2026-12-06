package tui

import (
	"fmt"
	"strings"

	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/report"
	"go.kenn.io/kit/tui/termtext"
)

// view is one of the TUI's pages; the number keys follow this order.
type view int

const (
	vChecklist view = iota
	vRecords
	vReview
	vPlan
	vSummary
	vChecks
	nViews
)

var viewNames = [nViews]string{"Checklist", "Records", "Review", "Plan", "Year by year", "Checks"}

// tone colours a cell or a whole row.
type tone int

const (
	plain tone = iota
	muted
	accent
	good
	warn
	bad
)

// col is a table column: a fixed width, or flex to take what is left.
type col struct {
	title string
	width int
	right bool
	flex  bool
}

// row is one line of a table. Header rows are section titles the cursor skips.
type row struct {
	id     string
	cells  []string
	tones  []tone // per cell; missing means plain
	header bool
	detail []string // "# " starts a heading; long lines wrap
}

// table is what a view shows in its list pane.
type table struct {
	pre   []string // lines above the table (summary figures)
	cols  []col
	rows  []row
	empty string // shown when there are no rows
}

// clean makes text from imported files safe to print: statements are
// untrusted, so escape sequences in them must never reach the terminal.
func clean(s string) string { return termtext.SanitizeLine(s) }

func (m *Model) table(v view) table {
	switch v {
	case vChecklist:
		return m.checklistTable()
	case vRecords:
		return m.recordsTable()
	case vReview:
		return m.reviewTable()
	case vPlan:
		return m.planTable()
	case vSummary:
		return m.summaryTable()
	default:
		return m.checksTable()
	}
}

func (m *Model) checklistTable() table {
	t := table{cols: []col{{width: 1}, {title: "", flex: true}, {width: 14, right: true}}, empty: "No data for this year. Import statements first: taxfold import FILE..."}
	if m.reportErr != nil {
		t.empty = "Could not compute the year: " + m.reportErr.Error()
		return t
	}
	r := m.report
	if r == nil {
		return t
	}
	if len(r.Tasks) > 0 {
		t.rows = append(t.rows, row{header: true, cells: []string{"", "What you need to do"}})
	}
	for _, k := range r.Tasks {
		due := ""
		if k.Due != "" {
			due = "by " + k.Due
		}
		d := []string{"# " + k.Title, k.Detail}
		if k.Due != "" {
			d = append(d, "", "Due: "+k.Due)
		}
		if k.Source != "" {
			d = append(d, "Source: "+k.Source)
		}
		t.rows = append(t.rows, row{id: "task:" + k.ID, cells: []string{"☐", k.Title, due}, tones: []tone{accent, plain, muted}, detail: d})
	}
	if len(r.Flags) > 0 {
		t.rows = append(t.rows, row{header: true, cells: []string{"", fmt.Sprintf("Needs your decision (%d)", len(r.Flags))}})
	}
	for _, f := range r.Flags {
		d := []string{"# Needs your decision", f.Message}
		if len(f.Refs) > 0 {
			d = append(d, "", fmt.Sprintf("# Rows behind it (%d)", len(f.Refs)))
			for _, ref := range first(f.Refs, 12) {
				d = append(d, m.describeRef(ref))
			}
			if len(f.Refs) > 12 {
				d = append(d, fmt.Sprintf("… and %d more", len(f.Refs)-12))
			}
		}
		t.rows = append(t.rows, row{id: "flag:" + f.ID, cells: []string{"!", f.Message, ""}, tones: []tone{warn}, detail: d})
	}
	if len(r.Figures) > 0 {
		t.rows = append(t.rows, row{header: true, cells: []string{"", "Figures"}})
	}
	for _, f := range r.Figures {
		label := f.Label
		if f.Form != "" && f.Form != "-" {
			label += " · " + f.Form
		}
		t.rows = append(t.rows, row{id: "fig:" + f.ID, cells: []string{"=", label, eur(f.Amount)}, tones: []tone{muted, plain, plain}})
	}
	return t
}

// figureDetail explains a figure: its rules and the rows behind it (the
// same chain as `taxfold explain`, AGENTS.md #2).
func (m *Model) figureDetail(id string) []string {
	e, err := m.explain(id)
	if err != nil {
		return []string{"# " + id, err.Error()}
	}
	f := e.Figure
	d := []string{"# " + f.Label, "Amount: " + eur(f.Amount)}
	if f.Form != "" && f.Form != "-" {
		d = append(d, "Form: "+f.Form)
	}
	d = append(d, "ID: "+f.ID)
	if f.Note != "" {
		d = append(d, "", f.Note)
	}
	if len(e.Rules) > 0 {
		d = append(d, "", "# Rules")
		for _, v := range e.Rules {
			d = append(d, fmt.Sprintf("%s: %s", v.Label, report.Value(v)), "  "+v.Source)
		}
	}
	if len(e.Records) > 0 {
		d = append(d, "", fmt.Sprintf("# Records (%d)", len(e.Records)))
		for _, r := range first(e.Records, 20) {
			d = append(d, fmt.Sprintf("%s  %s  %s  %s", r.Date, eur(r.Amount), clean(r.Institution), clean(r.Description)))
		}
		if len(e.Records) > 20 {
			d = append(d, fmt.Sprintf("… and %d more", len(e.Records)-20))
		}
	}
	if len(e.Trades) > 0 {
		d = append(d, "", fmt.Sprintf("# Trades (%d)", len(e.Trades)))
		for _, tr := range first(e.Trades, 20) {
			d = append(d, fmt.Sprintf("%s  %s %s %s  %s", tr.Date, tr.Side, report.Qty(tr.Qty), clean(tr.Asset), eur(tr.Total)))
		}
	}
	return d
}

// kindKeys are the single keys that queue a kind (moneyflow style).
var kindKeys = []struct {
	key  string
	kind model.Kind
}{
	{"t", model.KindTransfer}, {"s", model.KindSpending}, {"w", model.KindSalary},
	{"i", model.KindInterest}, {"d", model.KindDividendForeign}, {"e", model.KindDividendIrish},
	{"n", model.KindFundDistribution}, {"f", model.KindFee}, {"r", model.KindRefund},
	{"o", model.KindOtherIncome}, {"c", model.KindProceeds}, {"u", model.KindUnknown},
}

func kindForKey(k string) (model.Kind, bool) {
	for _, kk := range kindKeys {
		if kk.key == k {
			return kk.kind, true
		}
	}
	return "", false
}

// shownRecords are the year's records after the unclassified-only toggle
// and the search text.
func (m *Model) shownRecords() []model.Record {
	q := strings.ToLower(m.search)
	out := []model.Record{}
	for _, r := range m.recs.Records {
		if m.onlyUnknown && (r.Kind != model.KindUnknown || m.recs.Queued[r.ID] != "") {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(r.Description+" "+r.Institution+" "+r.Account), q) {
			continue
		}
		out = append(out, r)
	}
	return out
}

func (m *Model) recordsTable() table {
	t := table{cols: []col{{title: "Date", width: 10}, {title: "Institution", width: 12}, {title: "Description", flex: true}, {title: "Amount", width: 12, right: true}, {title: "Kind", width: 20}}}
	recs := m.shownRecords()
	t.empty = "No records in " + fmt.Sprint(m.year) + "."
	if m.onlyUnknown {
		t.empty = "Every record in " + fmt.Sprint(m.year) + " is classified or queued."
	}
	if m.search != "" {
		t.empty = fmt.Sprintf("No records match %q.", m.search)
	}
	for _, r := range recs {
		kind, kt := string(r.Kind), plain
		if r.Kind == model.KindUnknown {
			kt = warn
		}
		if q := m.recs.Queued[r.ID]; q != "" {
			kind, kt = "→ "+string(q), accent
		}
		amt := good
		if r.Amount.Minor < 0 {
			amt = plain
		}
		t.rows = append(t.rows, row{id: r.ID, cells: []string{r.Date, clean(r.Institution), clean(r.Description), eur(r.Amount), kind},
			tones: []tone{muted, plain, plain, amt, kt}, detail: m.recordDetail(r)})
	}
	return t
}

func (m *Model) recordDetail(r model.Record) []string {
	d := []string{"# " + clean(r.Description), "Amount: " + eur(r.Amount), "Date: " + r.Date, "Institution: " + clean(r.Institution)}
	if r.Account != "" {
		d = append(d, "Account: "+clean(r.Account))
	}
	if r.Balance != nil {
		d = append(d, "Balance after: "+eur(*r.Balance))
	}
	if r.Withheld.Minor != 0 {
		d = append(d, "Tax withheld: "+eur(r.Withheld))
	}
	by := r.KindBy
	switch {
	case by == "user":
		by = "you"
	case strings.HasPrefix(by, "rule:"):
		by = "rule " + strings.TrimPrefix(by, "rule:")
	}
	d = append(d, "", "Kind: "+string(r.Kind)+" (set by "+by+")")
	if q := m.recs.Queued[r.ID]; q != "" {
		d = append(d, "Queued: change to "+string(q)+". Press A to apply, x to drop.")
	}
	if r.Version > 1 {
		d = append(d, fmt.Sprintf("Corrected %d time(s); earlier versions are kept.", r.Version-1))
	}
	d = append(d, "", "# Source", fmt.Sprintf("%s, row %d (%s)", clean(m.files[r.FileHash]), r.Row, r.Profile), "Record "+r.ID)
	return d
}

func (m *Model) reviewTable() table {
	t := table{cols: []col{{title: "Date", width: 10}, {title: "Description", flex: true}, {title: "Amount", width: 12, right: true}, {title: "Change", width: 34}, {title: "By", width: 10}},
		empty: "Nothing queued. Press 2 for Records and a kind key (t, i, d, …) to queue a change."}
	if n := m.review.Unknown; n > 0 {
		t.pre = []string{fmt.Sprintf("%d unclassified record(s) in %d are not queued yet: press 2, then a to show only those.", n, m.year)}
	}
	for _, rw := range m.review.Rows {
		e, r := rw.Edit, rw.Record
		by, d := "you", m.recordDetail(r)
		if e.By != "" {
			by = e.By
			d = append(d, "", "# Suggested by "+e.By, e.Reason, "A model's suggestion is only a proposal: it changes nothing until you apply it.")
		}
		t.rows = append(t.rows, row{id: e.RecordID, cells: []string{r.Date, clean(r.Description), eur(r.Amount), string(e.From) + " → " + string(e.To), by},
			tones: []tone{muted, plain, plain, accent, muted}, detail: d})
	}
	return t
}

func (m *Model) planTable() table {
	t := table{cols: []col{{title: "Asset", flex: true}, {title: "Quantity", width: 14, right: true}, {title: "Cost", width: 13, right: true}, {title: "Break-even", width: 11, right: true}, {title: "Tax-free to", width: 12, right: true}},
		empty: "No shares or crypto held."}
	if m.planErr != nil {
		t.empty = "Could not build the plan: " + m.planErr.Error()
		return t
	}
	p := m.plan
	if p == nil {
		return t
	}
	t.pre = []string{
		fmt.Sprintf("Gains %s, losses %s, carried in %s: net %s.", eur(p.Gains), eur(p.Losses), eur(p.LossesCarried), eur(p.Net)),
		fmt.Sprintf("Tax-free room for further gains in %d: %s", p.Year, eur(p.TaxFree)),
	}
	for _, pay := range p.Payments {
		state := ""
		if pay.Past {
			state = " (closed)"
		}
		t.pre = append(t.pre, fmt.Sprintf("%s: CGT due %s%s", pay.Window, pay.Due, state))
	}
	for _, w := range p.Warnings {
		t.pre = append(t.pre, "! "+w)
	}
	t.pre = append(t.pre, "", fmt.Sprintf("Holdings as of %s (prices per unit, in euro, for selling the whole holding):", p.HoldingsAsOf))
	for _, h := range p.Holdings {
		d := []string{"# " + clean(h.Asset), "Quantity: " + report.Qty(h.Qty), "Cost: " + eur(h.Cost)}
		if h.Class != "" {
			d = append(d, "Class: "+string(h.Class))
		}
		if h.BreakEven != "" {
			d = append(d, "Break-even price: €"+h.BreakEven)
		}
		if h.TaxFreeUpTo != "" {
			d = append(d, "Selling it all stays tax-free up to: €"+h.TaxFreeUpTo)
		}
		if h.Value != nil {
			d = append(d, fmt.Sprintf("Value at your price €%s (%s): %s", h.Price, h.PriceID, eur(*h.Value)))
			if h.Unrealised != nil {
				d = append(d, "Gain if sold: "+eur(*h.Unrealised))
			}
			if h.TaxFreeQty != nil {
				d = append(d, fmt.Sprintf("Tax-free to sell now: %s (a gain of %s)", report.Qty(*h.TaxFreeQty), eur(*h.TaxFreeGain)))
			}
		}
		if len(h.Recent) > 0 {
			d = append(d, "", "# Bought in the last 4 weeks", "A sale now is matched with these first, latest first (s581).")
			for _, l := range h.Recent {
				d = append(d, fmt.Sprintf("%s  %s  %s", l.Date, report.Qty(l.Qty), eur(l.Cost)))
			}
		}
		if len(h.Lots) > 0 {
			d = append(d, "", "# Lots (first in, first out)")
			for _, l := range h.Lots {
				d = append(d, fmt.Sprintf("%s  %s  %s", l.Date, report.Qty(l.Qty), eur(l.Cost)))
			}
		}
		if p.Open && len(p.ExemptionNotes) > 0 {
			d = append(d, "", "# Before selling to use the exemption")
			for _, n := range p.ExemptionNotes {
				d = append(d, "· "+n.Text)
			}
		}
		t.rows = append(t.rows, row{id: h.Asset, cells: []string{clean(h.Asset), report.Qty(h.Qty), eur(h.Cost), euroOr(h.BreakEven), euroOr(h.TaxFreeUpTo)}, detail: d})
	}
	return t
}

func euroOr(s string) string {
	if s == "" {
		return "–"
	}
	return "€" + s
}

func (m *Model) summaryTable() table {
	t := table{cols: []col{{title: "Year", width: 6}, {title: "Interest", width: 12, right: true}, {title: "Dividends", width: 12, right: true}, {title: "Fund dist.", width: 12, right: true}, {title: "Fees", width: 11, right: true}, {title: "Gains", width: 12, right: true}, {title: "Losses", width: 12, right: true}, {title: "", flex: true}},
		empty: "No records yet."}
	if m.summaryErr != nil {
		t.empty = "Could not build the summary: " + m.summaryErr.Error()
		return t
	}
	s := m.summary
	if s == nil {
		return t
	}
	t.pre = []string{"Every year side by side, as received; the tax figures are on each year's Checklist."}
	if s.NotInEUR > 0 {
		t.pre = append(t.pre, fmt.Sprintf("! %d payment(s) not in euro are left out: fetch exchange rates with taxfold fx update.", s.NotInEUR))
	}
	for _, y := range s.Years {
		d := []string{fmt.Sprintf("# %d", y.Year), fmt.Sprintf("Other income: %s", eur(y.OtherIncome)), fmt.Sprintf("Disposals: %d", y.Disposals)}
		if len(y.Institutions) > 0 {
			d = append(d, "", "# By institution")
			for _, in := range y.Institutions {
				d = append(d, fmt.Sprintf("%s: interest %s, dividends %s, fund dist. %s, fees %s (%d records)", clean(in.Institution), eur(in.Interest), eur(in.Dividends), eur(in.FundDistributions), eur(in.Fees), in.Records))
			}
		}
		if len(y.Accounts) > 0 {
			d = append(d, "", "# Accounts with balances")
			for _, a := range y.Accounts {
				rate := a.EffectiveRate
				if rate == "" {
					rate = "–"
				}
				d = append(d, fmt.Sprintf("%s: average %s over %d days, interest %s, effective rate %s", clean(a.Account), eur(a.AverageBalance), a.Days, eur(a.Interest), rate))
			}
		}
		d = append(d, "", "# About fees")
		d = append(d, s.FeesNotes...)
		t.rows = append(t.rows, row{id: fmt.Sprint(y.Year), cells: []string{fmt.Sprint(y.Year), eur(y.Interest), eur(y.Dividends), eur(y.FundDistributions), eur(y.Fees), eur(y.Gains), eur(y.Losses), ""}, detail: d})
	}
	return t
}

func (m *Model) checksTable() table {
	c := m.checks
	t := table{cols: []col{{width: 1}, {title: "Check", width: 9}, {title: "Account", width: 22}, {title: "", flex: true}}, empty: "No records to check in " + fmt.Sprint(m.year) + "."}
	if len(c.Findings) > 0 {
		t.rows = append(t.rows, row{header: true, cells: []string{"", fmt.Sprintf("Possibly missing (%d)", len(c.Findings))}})
	}
	for _, f := range c.Findings {
		d := []string{"# " + clean(f.Account), f.Message}
		if len(f.Refs) > 0 {
			d = append(d, "", "# Rows")
			for _, ref := range first(f.Refs, 12) {
				d = append(d, m.describeRef(ref))
			}
		}
		t.rows = append(t.rows, row{id: f.ID, cells: []string{"!", f.Check, clean(f.Account), f.Message}, tones: []tone{warn, muted}, detail: d})
	}
	if len(c.Accounts) > 0 {
		t.rows = append(t.rows, row{header: true, cells: []string{"", "Accounts"}})
	}
	for _, a := range c.Accounts {
		mark, mt, msg := "✓", good, fmt.Sprintf("%d records, %s to %s, %d of %d months", a.Records, a.First, a.Last, a.ActiveMonths, a.SpanMonths)
		if !a.Checked {
			mark, mt, msg = "·", muted, "not checked: "+a.Reason
		}
		t.rows = append(t.rows, row{id: "acct:" + a.Name, cells: []string{mark, "", clean(a.Name), msg}, tones: []tone{mt}, detail: []string{"# " + clean(a.Name), msg}})
	}
	if m.docs != nil && len(m.docs.Items) > 0 {
		t.rows = append(t.rows, row{header: true, cells: []string{"", "Documents to keep"}})
	}
	if m.docs != nil {
		for _, d := range m.docs.Items {
			mark, mt := docMark(d.Status)
			detail := []string{"# " + clean(d.Institution), clean(d.Document), "", "Why: " + d.Why, "Status: " + docStatus[d.Status]}
			if d.Detail != "" {
				detail = append(detail, "", clean(d.Detail))
			}
			t.rows = append(t.rows, row{id: "doc:" + d.Institution + "\x00" + d.Document, cells: []string{mark, "keep", clean(d.Institution), clean(d.Document)}, tones: []tone{mt, muted}, detail: detail})
		}
	}
	return t
}

var docStatus = map[string]string{
	"covered":   "your imported files cover the year",
	"gaps":      "your files start late or stop early",
	"unchecked": "too few records to tell",
	"get":       "download it and keep it",
}

func docMark(status string) (string, tone) {
	switch status {
	case "covered":
		return "✓", good
	case "gaps":
		return "!", warn
	case "unchecked":
		return "·", muted
	}
	return "□", muted
}

// describeRef turns a record or trade ID into one readable line.
func (m *Model) describeRef(id string) string {
	if r, ok := m.a.S.Record(id); ok {
		return fmt.Sprintf("%s  %s  %s  %s", r.Date, eur(r.Amount), clean(r.Institution), clean(r.Description))
	}
	return id
}

func first[T any](xs []T, n int) []T {
	if len(xs) > n {
		return xs[:n]
	}
	return xs
}
