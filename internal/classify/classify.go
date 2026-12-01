// Package classify suggests a Kind for each record from simple, ordered,
// inspectable rules. Rules suggest; humans decide (AGENTS.md #6, #7).
package classify

import (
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
	{ID: "dividend", Contains: []string{"dividend"}, Sign: +1, Kind: model.KindDividendForeign},
	{ID: "salary", Contains: []string{"salary", "payroll", "wages"}, Sign: +1, Kind: model.KindSalary},
	{ID: "refund", Contains: []string{"refund"}, Sign: +1, Kind: model.KindRefund},
	{ID: "fee", Contains: []string{"fee", "charge"}, Sign: -1, Kind: model.KindFee},
	{ID: "spending-default", Sign: -1, Kind: model.KindSpending},
}

// Suggest returns the first matching rule's Kind and ID, or KindUnknown and "".
// Money coming in that no rule recognises stays unknown, so a human looks at it.
func Suggest(r model.Record) (model.Kind, string) {
	desc := strings.ToLower(r.Description)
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
