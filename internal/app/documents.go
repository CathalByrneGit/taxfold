package app

import (
	"fmt"
	"sort"
	"strings"

	"github.com/CathalByrneGit/taxfold/internal/checks"
	"github.com/CathalByrneGit/taxfold/internal/juris/ie"
)

// Documents is the year-end list of documents to download and keep, for
// each institution imported, with what the imported files already cover.
type Documents struct {
	Year   int           `json:"year"`
	AsOf   string        `json:"as_of"`
	Items  []DocumentDue `json:"items"`
	Notice string        `json:"notice"`
}

// DocumentDue is one document to have for the year.
type DocumentDue struct {
	Institution string `json:"institution"`
	Document    string `json:"document"`
	Why         string `json:"why"`
	// Status: "covered" (the imported files span the year), "gaps" (they
	// start late or stop early: Detail says where), "unchecked" (too few
	// records to tell), "get" (taxfold cannot tell from the files; download
	// and keep it).
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
}

// docSpec is a document an institution's customers should keep. Statement
// documents are checked against the records' dates; the rest cannot be.
type docSpec struct {
	doc, why  string
	statement bool
}

var (
	bankDocs = []docSpec{
		{"Statements or an export covering 1 January to 31 December", "every interest payment and fee in the year, and the balances checks compare", true},
	}
	irishBankDocs = append(bankDocs[:1:1], docSpec{"The interest and DIRT statement for the year (ask the bank if it is not sent)", "proves DIRT was deducted, so that interest needs no further tax", false})
	docTable      = map[string][]docSpec{
		"aib": irishBankDocs, "boi": irishBankDocs, "boi-pdf": irishBankDocs, "ptsb": irishBankDocs,
		"bunq": bankDocs, "revolut": bankDocs, "generic": bankDocs, "extracted": bankDocs,
		"raisin": append(bankDocs[:1:1], docSpec{"Each partner bank's year-end statement", "interest paid and any tax withheld abroad, per bank", false}),
		"revolut-trading": {
			{"The account statement export covering every year you have held shares", "the cost of shares sold comes from purchases in earlier years", false},
			{"The profit and loss statement for the year", "to compare with taxfold's gains and dividends", false},
		},
		"revolut-crypto": {{"The crypto account statement covering every year", "the cost of coins sold comes from purchases and rewards in earlier years", false}},
		"degiro-transactions": {
			{"The transactions export since your first purchase", "the cost of shares and funds sold comes from earlier years", false},
			{"The annual report for the year", "dividends, foreign tax withheld and costs, as DEGIRO reports them", false},
		},
		"degiro-account":   {{"The account statement for the year", "dividends, withholding tax, interest and fees", true}},
		"degiro-portfolio": {{"The portfolio on 31 December", "checks that taxfold's holdings match the broker's", false}},
		"trades":           {{"Your broker's annual statement", "to check the trades you entered by hand", false}},
	}
)

// Documents lists what to download and keep for a year.
func (a *App) Documents(year int) *Documents {
	c := a.Checks(year)
	out := &Documents{Year: year, AsOf: c.AsOf, Items: []DocumentDue{}, Notice: ie.Notice}

	// One entry per account (named as the Checks page names it) and profile.
	inst := map[string]string{}
	for _, p := range a.Profiles() {
		inst[p.Name] = p.Institution
	}
	byFile := map[string][]string{}
	fileSeen := map[string]bool{}
	for _, r := range a.S.Records() {
		n := checks.AccountName(r)
		if n != "" && !fileSeen[r.FileHash+"\x00"+n] {
			fileSeen[r.FileHash+"\x00"+n] = true
			byFile[r.FileHash] = append(byFile[r.FileHash], n)
		}
	}
	type key struct{ inst, profile string }
	seen := map[key]bool{}
	var keys []key
	for _, f := range a.S.Files() {
		names := byFile[f.Hash]
		if len(names) == 0 { // trades, or a file with no cash records
			name := inst[f.Profile]
			if name == "" {
				name = f.Profile
			}
			names = []string{name}
		}
		for _, n := range names {
			if k := (key{n, f.Profile}); !seen[k] {
				seen[k] = true
				keys = append(keys, k)
			}
		}
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].inst != keys[j].inst {
			return keys[i].inst < keys[j].inst
		}
		return keys[i].profile < keys[j].profile
	})
	added := map[string]bool{}
	for _, k := range keys {
		specs, ok := docTable[k.profile]
		if !ok { // a person's own mapping: a bank statement
			specs = bankDocs
		}
		for _, s := range specs {
			if added[k.inst+"\x00"+s.doc] {
				continue
			}
			added[k.inst+"\x00"+s.doc] = true
			d := DocumentDue{Institution: k.inst, Document: s.doc, Why: s.why, Status: "get"}
			if s.statement {
				d.Status, d.Detail = coverage(c.Accounts, c.Findings, k.inst)
			}
			out.Items = append(out.Items, d)
		}
	}
	return out
}

// coverage says whether an account's records span the year, from the
// completeness checks (the same rules the Checks page shows).
func coverage(accts []checks.Account, findings []checks.Finding, inst string) (string, string) {
	var gaps, unchecked []string
	found := false
	for _, a := range accts {
		if a.Name != inst {
			continue
		}
		found = true
		if !a.Checked {
			unchecked = append(unchecked, fmt.Sprintf("%s: %s.", a.Name, a.Reason))
		}
	}
	for _, f := range findings {
		if f.Check == "coverage" && f.Account == inst {
			gaps = append(gaps, f.Message)
		}
	}
	switch {
	case !found:
		return "get", "no records from it in this year"
	case len(gaps) > 0:
		return "gaps", strings.Join(append(gaps, unchecked...), " ")
	case len(unchecked) > 0:
		return "unchecked", strings.Join(unchecked, " ")
	}
	return "covered", ""
}
