package checks

import (
	"fmt"
	"reflect"
	"sort"
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/money"
)

var seq int

func rec(inst, acct, date string, cents int64, kind model.Kind) model.Record {
	seq++
	return model.Record{ID: fmt.Sprintf("r%d", seq), Institution: inst, Account: acct, Date: date,
		Amount: money.New(cents, "EUR"), Kind: kind}
}

// monthly returns one spending record on the 10th of each listed month of 2026.
func monthly(inst string, months ...int) []model.Record {
	var out []model.Record
	for _, m := range months {
		out = append(out, rec(inst, "", fmt.Sprintf("2026-%02d-10", m), -1000, model.KindSpending))
	}
	return out
}

func ids(fs []Finding, check string) []string {
	out := []string{}
	for _, f := range fs {
		if f.Check == check {
			out = append(out, f.ID)
		}
	}
	sort.Strings(out)
	return out
}

func TestLastFullMonth(t *testing.T) {
	for _, c := range []struct {
		asOf string
		want int
	}{
		{"2025-12-31", 0}, // year not started
		{"2026-01-15", 0}, // January not over
		{"2026-02-01", 1},
		{"2026-12-01", 11},
		{"2027-01-01", 12},
		{"bad", 12},
	} {
		if got := lastFullMonth(2026, c.asOf); got != c.want {
			t.Errorf("%s: got %d, want %d", c.asOf, got, c.want)
		}
	}
}

func TestWhichAccountsAreChecked(t *testing.T) {
	for _, c := range []struct {
		name    string
		months  []int
		checked bool
	}{
		{"two records: below minRecords", []int{1, 2}, false},
		{"three records: on minRecords", []int{1, 2, 3}, true},
		{"active in 3 of 7 months: below half", []int{1, 4, 7}, false},
		{"active in 3 of 6 months: exactly half", []int{1, 3, 6}, true},
		{"active in 4 of 6 months: above half", []int{1, 2, 3, 6}, true},
	} {
		res := Run(2026, "2027-01-01", monthly("Bank", c.months...))
		a := res.Accounts[0]
		if a.Checked != c.checked {
			t.Errorf("%s: checked = %v (%+v)", c.name, a.Checked, a)
		}
		if !a.Checked && (a.Reason == "" || len(res.Findings) != 0) {
			t.Errorf("%s: unchecked account needs a reason and no findings: %+v", c.name, res)
		}
	}
}

func TestCoverageAndGaps(t *testing.T) {
	for _, c := range []struct {
		name   string
		asOf   string
		months []int
		want   []string
	}{
		{"full year", "2027-01-01", []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}, []string{}},
		{"starts in February", "2027-01-01", []int{2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}, []string{"coverage.start.bank"}},
		{"stops in October, year over", "2027-01-01", []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}, []string{"coverage.end.bank"}},
		{"stops in November, asked on 1 December", "2026-12-01", []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11}, []string{}},
		{"stops in October, asked on 1 December", "2026-12-01", []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}, []string{"coverage.end.bank"}},
		{"gap in April and May", "2027-01-01", []int{1, 2, 3, 6, 7, 8, 9, 10, 11, 12}, []string{"gap.bank.2026-04", "gap.bank.2026-05"}},
	} {
		res := Run(2026, c.asOf, monthly("Bank", c.months...))
		got := append(ids(res.Findings, "coverage"), ids(res.Findings, "gap")...)
		sort.Strings(got)
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func TestTransfers(t *testing.T) {
	out := func(inst, date string, cents int64) model.Record {
		return rec(inst, "", date, -cents, model.KindTransfer)
	}
	in := func(inst, date string, cents int64) model.Record {
		return rec(inst, "", date, cents, model.KindTransfer)
	}
	for _, c := range []struct {
		name      string
		recs      []model.Record
		unmatched int
	}{
		{"same day", []model.Record{out("A", "2026-03-02", 500), in("B", "2026-03-02", 500)}, 0},
		{"5 days apart: on the window", []model.Record{out("A", "2026-03-02", 500), in("B", "2026-03-07", 500)}, 0},
		{"6 days apart: outside", []model.Record{out("A", "2026-03-02", 500), in("B", "2026-03-08", 500)}, 2},
		{"in before out", []model.Record{in("B", "2026-03-01", 500), out("A", "2026-03-03", 500)}, 0},
		{"different amount", []model.Record{out("A", "2026-03-02", 500), in("B", "2026-03-02", 501)}, 2},
		{"same account both sides", []model.Record{out("A", "2026-03-02", 500), in("A", "2026-03-02", 500)}, 2},
		{"one in, two outs", []model.Record{out("A", "2026-03-02", 500), out("C", "2026-03-04", 500), in("B", "2026-03-04", 500)}, 1},
		{"only one side", []model.Record{out("A", "2026-03-02", 500)}, 1},
		{"other kinds ignored", []model.Record{rec("A", "", "2026-03-02", -500, model.KindSpending)}, 0},
	} {
		got := ids(Run(2026, "2027-01-01", c.recs).Findings, "transfer")
		if len(got) != c.unmatched {
			t.Errorf("%s: %d unmatched (%v), want %d", c.name, len(got), got, c.unmatched)
		}
	}
	// The closest date wins, so the leftover is the far one.
	o := out("A", "2026-03-02", 500)
	far, near := in("B", "2026-03-06", 500), in("C", "2026-03-03", 500)
	got := ids(Run(2026, "2027-01-01", []model.Record{o, far, near}).Findings, "transfer")
	if !reflect.DeepEqual(got, []string{"transfer." + far.ID}) {
		t.Errorf("closest match: leftover %v, want the far one", got)
	}
}

func TestEmptyAndOtherYears(t *testing.T) {
	res := Run(2026, "2027-01-01", monthly("Bank", 1, 2, 3)[:0])
	if res.Accounts == nil || res.Findings == nil {
		t.Fatal("lists must be [], not nil")
	}
	r := rec("Bank", "", "2025-06-01", -500, model.KindTransfer)
	if res := Run(2026, "2027-01-01", []model.Record{r}); len(res.Accounts) != 0 || len(res.Findings) != 0 {
		t.Fatalf("records from other years must be ignored: %+v", res)
	}
}

func TestAccountsSplitByAccount(t *testing.T) {
	recs := append(monthly("Revolut", 1, 2, 3), rec("Revolut", "Savings", "2026-01-05", 100, model.KindInterest))
	res := Run(2026, "2026-04-01", recs)
	var names []string
	for _, a := range res.Accounts {
		names = append(names, a.Name)
	}
	if !reflect.DeepEqual(names, []string{"Revolut", "Revolut (Savings)"}) {
		t.Fatalf("accounts = %v", names)
	}
}

func TestSlug(t *testing.T) {
	for in, want := range map[string]string{
		"AIB (************0001)": "aib-0001",
		"Revolut (Current)":      "revolut-current",
		"bunq":                   "bunq",
		"--Ex  Bank--":           "ex-bank",
	} {
		if got := slug(in); got != want {
			t.Errorf("slug(%q) = %q, want %q", in, got, want)
		}
	}
}
