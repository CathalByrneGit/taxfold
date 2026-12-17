package assist

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"

	"github.com/CathalByrneGit/taxfold/internal/model"
)

// SortInstructions is the question a decision model is asked about each line.
const SortInstructions = "This is one line from an Irish bank or broker statement. Money in is positive, money out negative. What kind of line is it?"

// sortHelp describes each kind to a decision model. It is the wording scored
// by testdata/eval; change it there too and re-run that.
var sortHelp = map[model.Kind]string{
	model.KindTransfer:         "money moved between the person's own accounts",
	model.KindSpending:         "ordinary purchases, bills and outgoings",
	model.KindSalary:           "pay or pension from an employer",
	model.KindInterest:         "deposit or savings interest received",
	model.KindDividendIrish:    "dividend from an Irish-resident company",
	model.KindDividendForeign:  "dividend from a non-Irish company (not a fund)",
	model.KindFundDistribution: "payout from a fund or ETF",
	model.KindFee:              "a bank or broker fee or charge",
	model.KindRefund:           "a refund of an earlier payment",
	model.KindProceeds:         "cash from selling shares or crypto",
	model.KindOtherIncome:      "rent, freelance work or other earnings that may be taxable",
	model.KindUnknown:          "cannot tell from this line; a person must decide",
}

var moneyInOnly = map[model.Kind]bool{model.KindSalary: true, model.KindInterest: true, model.KindDividendIrish: true,
	model.KindDividendForeign: true, model.KindFundDistribution: true, model.KindRefund: true, model.KindProceeds: true, model.KindOtherIncome: true}
var moneyOutOnly = map[model.Kind]bool{model.KindSpending: true, model.KindFee: true}

// SortOptions are the kinds a line could be, given which way the money went:
// money coming in is never offered as spending, nor money going out as salary.
func SortOptions(minor int64) map[string]string {
	out := map[string]string{}
	for k, h := range sortHelp {
		if minor > 0 && moneyOutOnly[k] || minor < 0 && moneyInOnly[k] {
			continue
		}
		out[string(k)] = h
	}
	return out
}

// SortLine is how one record is put to a decision model, redacted.
func SortLine(r model.Record) (line string, redacted bool) {
	desc, changed := redactCell("description", r.Description)
	return fmt.Sprintf("%s | %s | %s", r.Institution, desc, r.Amount), changed
}

// SortPrompt is what the person is shown before records go to a decision
// model: the question, the possible answers and every line.
func SortPrompt(recs []model.Record) *Prompt {
	var names []string
	for k, h := range sortHelp {
		names = append(names, fmt.Sprintf("- %s: %s", k, h))
	}
	sort.Strings(names)
	p := &Prompt{Rows: len(recs), System: SortInstructions + "\n\nPossible answers (only those that fit money in or out are offered):\n" + strings.Join(names, "\n")}
	var lines []string
	for _, r := range recs {
		l, changed := SortLine(r)
		if changed {
			p.Redacted++
		}
		lines = append(lines, l)
	}
	p.User = strings.Join(lines, "\n")
	sum := sha256.Sum256([]byte(p.System + "\x00" + p.User))
	p.SHA256 = hex.EncodeToString(sum[:])
	return p
}
