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
		{"DIVIDEND EXAMPLE INC", 7500, model.KindDividendForeign},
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

func TestDividendOrigin(t *testing.T) {
	for _, c := range []struct {
		desc          string
		net, withheld int64
		want          model.Kind
	}{
		{"CAIRN HOMES PLC DIV LESS DWT 25%", 1575, 0, model.KindDividendIrish},
		{"IRISH DIVIDEND NET OF DWT DALATA", 638, 0, model.KindDividendIrish},
		{"Dividend CRH PLC", 1840, 0, model.KindUnknown},
		{"DIVIDEND AIB GROUP PLC", 2280, 0, model.KindUnknown},
		{"Dividend CRH PLC", 7500, 2500, model.KindUnknown},
		{"Dividend SOMETHING", 7600, 2400, model.KindUnknown},
		{"Dividend SOMETHING", 7700, 2300, model.KindDividendForeign},
		{"Dividend SOMETHING", 7300, 2700, model.KindDividendForeign},
		{"Dividend SOMETHING", 8500, 1500, model.KindDividendForeign},
		{"Dividend APPLE INC", 384, 0, model.KindDividendForeign},
		{"MSFT dividend USD", 511, 0, model.KindDividendForeign},
		{"DIVIDEND PEP", 337, 0, model.KindUnknown},
	} {
		r := model.Record{Description: c.desc, Amount: money.New(c.net, "EUR"), Withheld: money.New(c.withheld, "EUR")}
		if got, _ := Suggest(r); got != c.want {
			t.Errorf("%s (withheld %d): got %s, want %s", c.desc, c.withheld, got, c.want)
		}
	}
}
