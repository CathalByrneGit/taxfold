package classify

import (
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/money"
)

func TestSuggest(t *testing.T) {
	cases := []struct {
		desc  string
		minor int64
		want  model.Kind
	}{
		{"INTEREST Interest earned", 184, model.KindInterest},
		{"Interest payout", 321, model.KindInterest},
		{"SALARY EXAMPLE EMPLOYER", 310000, model.KindSalary},
		{"DIVIDEND EXAMPLE PLC", 7500, model.KindDividendForeign},
		{"TRANSFER To Savings", -30000, model.KindTransfer},
		{"Example Person Savings top-up", 121000, model.KindTransfer},
		{"Example Grocer", -4215, model.KindSpending},
		{"Payment from A Friend", 2500, model.KindUnknown}, // money in, no rule: a human decides
		{"Interest charge on overdraft", -500, model.KindFee},
	}
	for _, c := range cases {
		got, _ := Suggest(model.Record{Description: c.desc, Amount: money.New(c.minor, "EUR")})
		if got != c.want {
			t.Errorf("Suggest(%q, %d) = %s, want %s", c.desc, c.minor, got, c.want)
		}
	}
}
