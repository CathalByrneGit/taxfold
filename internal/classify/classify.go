// Package classify suggests a Kind for each record from simple, ordered,
// inspectable rules. Rules suggest; humans decide (AGENTS.md #6, #7).
package classify

import (
	"regexp"
	"strings"

	"github.com/CathalByrneGit/taxfold/internal/model"
)

// Rule matches a lower-cased description substring and an amount sign.
type Rule struct {
	ID       string
	Contains []string   // any of these substrings (lower case)
	Sign     int        // +1 money in, -1 money out, 0 either
	Kind     model.Kind //
}

// Rules is the default rule set, checked in order. First match wins.
var Rules = []Rule{
	{ID: "transfer-own", Contains: []string{"to savings", "from savings", "top-up", "topup", "transfer to", "transfer from", "exchanged to", "vault"}, Kind: model.KindTransfer},
	{ID: "interest", Contains: []string{"interest", "zinsen", "rente", "intérêts"}, Sign: +1, Kind: model.KindInterest},
	{ID: "fund-distribution", Contains: []string{"distribution", "ucits", " etf"}, Sign: +1, Kind: model.KindFundDistribution},
	{ID: "salary", Contains: []string{"salary", "payroll", "wages"}, Sign: +1, Kind: model.KindSalary},
	{ID: "refund", Contains: []string{"refund"}, Sign: +1, Kind: model.KindRefund},
	{ID: "fee", Contains: []string{"fee", "charge"}, Sign: -1, Kind: model.KindFee},
	{ID: "spending-default", Sign: -1, Kind: model.KindSpending},
}

// Suggest returns the first matching rule's Kind and ID, or KindUnknown and "".
// Money coming in that no rule recognises stays unknown, so a human looks at it.
func Suggest(r model.Record) (model.Kind, string) {
	desc := strings.ToLower(r.Description)
	if k, id, ok := dividend(r, desc); ok {
		return k, id
	}
	sign := 0
	switch {
	case r.Amount.Minor > 0:
		sign = 1
	case r.Amount.Minor < 0:
		sign = -1
	}
	for _, rule := range Rules {
		if rule.Sign != 0 && rule.Sign != sign {
			continue
		}
		if len(rule.Contains) == 0 {
			return rule.Kind, rule.ID
		}
		for _, c := range rule.Contains {
			if strings.Contains(desc, c) {
				return rule.Kind, rule.ID
			}
		}
	}
	return model.KindUnknown, ""
}

var (
	irishDividend = regexp.MustCompile(`\bdwt\b|\birish dividend\b`)
	// Company forms and currencies that an Irish company's dividend line
	// would not carry. "plc" is deliberately absent: it is Irish and British.
	foreignDividend = regexp.MustCompile(`\b(inc|incorporated|corp|corporation|co|nv|ag|se|sa|usd|gbp|chf)\b`)
	beforeDividend  = regexp.MustCompile(`interest|zinsen|rente|intérêts|distribution|ucits| etf|to savings|from savings|top-up|topup|transfer to|transfer from|exchanged to|vault`)
)

// dividend decides a dividend line only where there is evidence of where it
// came from. An Irish dividend has had 25% DWT taken off, which is a credit
// for the person, so "it says dividend" is not enough to call it foreign:
// without evidence the line stays unknown for a human (AGENTS.md #7).
func dividend(r model.Record, desc string) (model.Kind, string, bool) {
	if r.Amount.Minor <= 0 || !strings.Contains(desc, "dividend") && !irishDividend.MatchString(desc) || beforeDividend.MatchString(desc) {
		return "", "", false
	}
	if irishDividend.MatchString(desc) {
		return model.KindDividendIrish, "dividend-irish", true
	}
	if w := r.Withheld.Minor; w > 0 {
		// Percent of the gross, to the nearest whole. 25% is what DWT takes,
		// and some other countries too, so it decides nothing.
		gross := r.Amount.Minor + w
		if pct := (w*100 + gross/2) / gross; pct < 24 || pct > 26 {
			return model.KindDividendForeign, "dividend-foreign-tax", true
		}
		return model.KindUnknown, "", true
	}
	if foreignDividend.MatchString(desc) {
		return model.KindDividendForeign, "dividend-foreign", true
	}
	return model.KindUnknown, "", true
}
