package checks

import (
	"fmt"
	"sort"
	"strings"

	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/money"
)

// maxBalanceFindings caps how many running-balance mismatches are listed
// for one statement; the rest are counted in the last finding.
const maxBalanceFindings = 3

// BalanceKey groups records of one account for balance checks. Text-PDF
// statements label each page as its account, so they group by institution.
func BalanceKey(r model.Record) string {
	if strings.HasPrefix(r.Account, "PDF ") {
		return r.Institution
	}
	return accountName(r)
}

// OrderedBalances returns one file's records that show a balance, in the
// order the balances run (oldest first). A statement may list newest
// first; the order whose balances follow from the amounts with fewer
// breaks is used.
func OrderedBalances(recs []model.Record) []model.Record {
	var rows []model.Record
	for _, r := range recs {
		if r.Balance != nil && r.Balance.Currency == r.Amount.Currency {
			rows = append(rows, r)
		}
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Row < rows[j].Row })
	breaks := func(rs []model.Record) int {
		n := 0
		for i := 1; i < len(rs); i++ {
			if rs[i-1].Balance.Minor+rs[i].Amount.Minor != rs[i].Balance.Minor {
				n++
			}
		}
		return n
	}
	rev := make([]model.Record, len(rows))
	for i, r := range rows {
		rev[len(rows)-1-i] = r
	}
	if breaks(rev) < breaks(rows) || (breaks(rev) == breaks(rows) && len(rows) > 1 && rows[0].Date > rows[len(rows)-1].Date) {
		return rev
	}
	return rows
}

// checkBalances compares each printed balance with the one before it plus
// the transaction: a difference means a transaction is missing from the
// file. Between two statements of the same account, a difference means a
// statement (or part of one) is missing.
func checkBalances(year int, recs []model.Record) []Finding {
	byAcct := map[string]map[string][]model.Record{} // account -> file -> records
	var accts []string
	for _, r := range recs {
		if r.Balance == nil {
			continue
		}
		k := BalanceKey(r)
		if byAcct[k] == nil {
			byAcct[k] = map[string][]model.Record{}
			accts = append(accts, k)
		}
		byAcct[k][r.FileHash] = append(byAcct[k][r.FileHash], r)
	}
	sort.Strings(accts)
	var out []Finding
	inYear := func(date string) bool { return strings.HasPrefix(date, fmt.Sprint(year)) }
	for _, acct := range accts {
		type run struct{ rows []model.Record }
		var runs []run
		for _, rs := range byAcct[acct] {
			if o := OrderedBalances(rs); len(o) > 0 {
				runs = append(runs, run{o})
			}
		}
		sort.Slice(runs, func(i, j int) bool { return runs[i].rows[0].Date < runs[j].rows[0].Date })
		for _, rn := range runs {
			listed, more := 0, 0
			for i := 1; i < len(rn.rows); i++ {
				prev, cur := rn.rows[i-1], rn.rows[i]
				want := prev.Balance.Minor + cur.Amount.Minor
				if want == cur.Balance.Minor || !inYear(cur.Date) {
					continue
				}
				if listed == maxBalanceFindings {
					more++
					continue
				}
				listed++
				out = append(out, Finding{ID: fmt.Sprintf("balance.%s.%s", slug(acct), cur.ID), Check: "balance", Account: acct,
					Message: fmt.Sprintf("The balance after %s (%s) plus the next transaction (%s, %s) gives %s, but the statement shows %s: %s is missing between them, or the statement was misread.",
						prev.Date, prev.Balance, cur.Date, cur.Amount, money.New(want, cur.Balance.Currency), cur.Balance, money.New(cur.Balance.Minor-want, cur.Balance.Currency)),
					Refs: []string{prev.ID, cur.ID}})
			}
			if more > 0 {
				out = append(out, Finding{ID: fmt.Sprintf("balance.%s.more.%s", slug(acct), rn.rows[0].FileHash[:12]), Check: "balance", Account: acct,
					Message: fmt.Sprintf("%d more balances in the same statement do not follow from the transactions.", more), Refs: []string{}})
			}
		}
		// Between statements: the next statement's first balance should follow
		// from the last one before it.
		for i := 1; i < len(runs); i++ {
			a, b := runs[i-1].rows, runs[i].rows
			last, first := a[len(a)-1], b[0]
			if first.Date < last.Date || !inYear(first.Date) {
				continue // overlapping exports, or another year
			}
			want := last.Balance.Minor + first.Amount.Minor
			if want == first.Balance.Minor {
				continue
			}
			out = append(out, Finding{ID: fmt.Sprintf("balance-gap.%s.%s", slug(acct), first.ID), Check: "balance", Account: acct,
				Message: fmt.Sprintf("Between %s and %s the balance moved by %s that no imported statement explains: a statement may be missing for that period.",
					last.Date, first.Date, money.New(first.Balance.Minor-want, first.Balance.Currency)),
				Refs: []string{last.ID, first.ID}})
		}
	}
	return out
}
