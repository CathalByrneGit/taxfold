package assist

import (
	"strings"
	"testing"
)

func TestWithTags(t *testing.T) {
	for _, c := range []struct{ question, want string }{
		{"biggest this year", ""},
		{"biggest in #trades", "querying: trades."},
		{"#Payments and #trades and #payments", "querying: payments, trades."},
		{"what is #tradesmen", ""},
		{"payments by month", ""},
	} {
		got := WithTags(&Prompt{User: "Q\n"}, c.question).User
		if c.want == "" && got != "Q\n" || c.want != "" && !strings.Contains(got, c.want) {
			t.Errorf("%q: %q", c.question, got)
		}
	}
}
