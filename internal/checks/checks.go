// Package checks looks for signs that a tax year's records are incomplete:
// statements that start late or stop early, months with no records,
// transfers between your own accounts where only one side was imported, and
// printed balances that do not follow from the transactions.
//
// These are data checks, not tax rules. A finding is a prompt to look, never
// a figure, and an account with too few records to judge is reported as not
// checked rather than guessed about (AGENTS.md #7).
package checks

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/CathalByrneGit/taxfold/internal/model"
)

// Thresholds. They decide what is worth flagging, not what is taxed.
const (
	// minRecords is the fewest records in a year for an account's coverage to be judged.
	minRecords = 3
	// An account is checked for gaps only if it has records in at least half
	// the months it spans; a savings account paid interest twice a year is
	// quiet, not incomplete.
	minActiveNum, minActiveDen = 1, 2
	// transferWindowDays is how far apart the two sides of a transfer between
	// your own accounts may be dated (weekends, bank holidays, clearing).
	transferWindowDays = 5
)

// Finding is one thing worth a look.
type Finding struct {
	ID      string   `json:"id"`
	Check   string   `json:"check"` // "coverage", "gap", "transfer" or "balance"
	Account string   `json:"account"`
	Message string   `json:"message"`
	Refs    []string `json:"refs"`
}

// Account summarises one account's records in the year.
type Account struct {
	Name         string `json:"name"` // institution, plus account if known
	Records      int    `json:"records"`
	First        string `json:"first"`
	Last         string `json:"last"`
	ActiveMonths int    `json:"active_months"`
	SpanMonths   int    `json:"span_months"`
	Checked      bool   `json:"checked"`
	Reason       string `json:"reason,omitempty"` // why it was not checked
}

// Result is every account and finding for a year.
type Result struct {
	Year     int       `json:"year"`
	AsOf     string    `json:"as_of"`
	Accounts []Account `json:"accounts"`
	Findings []Finding `json:"findings"`
}

// Run checks a year's records as of a date (model.DateLayout).
func Run(year int, asOf string, recs []model.Record) Result {
	res := Result{Year: year, AsOf: asOf, Accounts: []Account{}, Findings: []Finding{}}
	byAcct := map[string][]model.Record{}
	var names []string
	for _, r := range recs {
		if r.Year() != year {
			continue
		}
		n := accountName(r)
		if _, ok := byAcct[n]; !ok {
			names = append(names, n)
		}
		byAcct[n] = append(byAcct[n], r)
	}
	sort.Strings(names)
	lastFull := lastFullMonth(year, asOf)
	for _, n := range names {
		acct, fs := checkAccount(year, n, byAcct[n], lastFull)
		res.Accounts = append(res.Accounts, acct)
		res.Findings = append(res.Findings, fs...)
	}
	res.Findings = append(res.Findings, checkTransfers(year, recs)...)
	res.Findings = append(res.Findings, checkBalances(year, recs)...)
	return res
}

// AccountName is how checks name a record's account: the institution, and
// the account in brackets when it has one of its own.
func AccountName(r model.Record) string { return accountName(r) }

func accountName(r model.Record) string {
	if r.Account == "" || r.Account == r.Institution {
		return r.Institution
	}
	return r.Institution + " (" + r.Account + ")"
}

// slug makes a stable, readable ID part: lower-case letters and digits,
// with every other run of characters as one dash.
func slug(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			b.WriteRune(r)
			dash = false
			continue
		}
		dash = true
	}
	return b.String()
}

// lastFullMonth is the last month (1-12) of year that had ended by asOf, or
// 0 if none had. A future year has none; a past year has all twelve.
func lastFullMonth(year int, asOf string) int {
	t, err := time.Parse(model.DateLayout, asOf)
	if err != nil {
		return 12
	}
	switch {
	case t.Year() > year:
		return 12
	case t.Year() < year:
		return 0
	}
	return int(t.Month()) - 1
}

func month(date string) int {
	t, err := time.Parse(model.DateLayout, date)
	if err != nil {
		return 0
	}
	return int(t.Month())
}

func monthName(year, m int) string {
	return time.Date(year, time.Month(m), 1, 0, 0, 0, 0, time.UTC).Format("January 2006")
}

func checkAccount(year int, name string, recs []model.Record, lastFull int) (Account, []Finding) {
	sort.SliceStable(recs, func(i, j int) bool { return recs[i].Date < recs[j].Date })
	a := Account{Name: name, Records: len(recs), First: recs[0].Date, Last: recs[len(recs)-1].Date}
	first, last := month(a.First), month(a.Last)
	active := map[int]bool{}
	for _, r := range recs {
		active[month(r.Date)] = true
	}
	a.ActiveMonths, a.SpanMonths = len(active), last-first+1
	switch {
	case a.Records < minRecords:
		a.Reason = fmt.Sprintf("only %d record(s) this year: too few to tell whether any are missing", a.Records)
		return a, nil
	case a.ActiveMonths*minActiveDen < a.SpanMonths*minActiveNum:
		a.Reason = fmt.Sprintf("records in %d of %d months: too irregular to tell whether any are missing", a.ActiveMonths, a.SpanMonths)
		return a, nil
	}
	a.Checked = true
	key := slug(name)
	var out []Finding
	if first > 1 {
		out = append(out, Finding{ID: "coverage.start." + key, Check: "coverage", Account: name, Refs: []string{recs[0].ID},
			Message: fmt.Sprintf("%s records start on %s. If the account was open before then, import its earlier %d statements.", name, a.First, year)})
	}
	if lastFull > 0 && last < lastFull {
		out = append(out, Finding{ID: "coverage.end." + key, Check: "coverage", Account: name, Refs: []string{recs[len(recs)-1].ID},
			Message: fmt.Sprintf("%s records stop on %s, but %s has ended. If the account was still open, import the later statements.", name, a.Last, monthName(year, lastFull))})
	}
	for m := first + 1; m < last; m++ {
		if !active[m] {
			out = append(out, Finding{ID: fmt.Sprintf("gap.%s.%d-%02d", key, year, m), Check: "gap", Account: name, Refs: []string{},
				Message: fmt.Sprintf("%s has no records in %s, though it has records before and after. A statement may be missing.", name, monthName(year, m))})
		}
	}
	return a, out
}

// checkTransfers pairs each transfer out of one account with a transfer of
// the same amount into another within the window, closest date first. What
// is left over has only one side imported.
func checkTransfers(year int, recs []model.Record) []Finding {
	var outs, ins []model.Record
	for _, r := range recs {
		if r.Year() != year || r.Kind != model.KindTransfer || r.Amount.Minor == 0 {
			continue
		}
		if r.Amount.Minor < 0 {
			outs = append(outs, r)
		} else {
			ins = append(ins, r)
		}
	}
	matched := map[string]bool{}
	for _, o := range outs {
		best, bestDays := -1, transferWindowDays+1
		for i, in := range ins {
			if matched[in.ID] || in.Amount.Currency != o.Amount.Currency || in.Amount.Minor != -o.Amount.Minor || accountName(in) == accountName(o) {
				continue
			}
			if d := daysApart(o.Date, in.Date); d < bestDays {
				best, bestDays = i, d
			}
		}
		if best >= 0 {
			matched[o.ID], matched[ins[best].ID] = true, true
		}
	}
	var left []model.Record
	for _, r := range append(outs, ins...) {
		if !matched[r.ID] {
			left = append(left, r)
		}
	}
	sort.SliceStable(left, func(i, j int) bool {
		if left[i].Date != left[j].Date {
			return left[i].Date < left[j].Date
		}
		return left[i].ID < left[j].ID
	})
	out := []Finding{}
	for _, r := range left {
		amt, dir, other := r.Amount, "into", "going out of"
		if amt.Minor < 0 {
			amt.Minor, dir, other = -amt.Minor, "out of", "coming in to"
		}
		out = append(out, Finding{ID: "transfer." + r.ID, Check: "transfer", Account: accountName(r), Refs: []string{r.ID},
			Message: fmt.Sprintf("Transfer of %s %s %s on %s has no matching payment %s another imported account within %d days. "+
				"If it was between your own accounts, import the other account's statement; if not, reclassify it.",
				amt, dir, accountName(r), r.Date, other, transferWindowDays)})
	}
	return out
}

func daysApart(a, b string) int {
	ta, err1 := time.Parse(model.DateLayout, a)
	tb, err2 := time.Parse(model.DateLayout, b)
	if err1 != nil || err2 != nil {
		return 1 << 30
	}
	d := int(ta.Sub(tb).Hours() / 24)
	if d < 0 {
		d = -d
	}
	return d
}
