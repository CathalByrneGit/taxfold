package app

import (
	"testing"
	"time"

	"github.com/CathalByrneGit/taxfold/internal/model"
)

func TestSummary(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	cash := "date,description,amount,currency\n" +
		"2025-03-31,Interest payment,10.00,EUR\n" +
		"2026-03-31,Interest payment,12.50,EUR\n" +
		"2026-06-30,Interest payment,4.00,EUR\n" +
		"2026-04-01,Dividend EXAMPLE CORP,8.50,EUR\n" +
		"2026-05-01,Custody fee,-1.20,EUR\n" +
		"2026-07-01,Dividend OTHER CORP,5.00,USD\n"
	if _, err := a.Import("cash.csv", []byte(cash), ""); err != nil {
		t.Fatal(err)
	}
	trades := "date,asset,side,quantity,total_eur\n2025-01-05,X,buy,2,100.00\n2025-06-05,X,sell,1,80.00\n2026-02-01,X,sell,1,90.00\n"
	if _, err := a.Import("trades.csv", []byte(trades), ""); err != nil {
		t.Fatal(err)
	}
	s, err := a.Summary()
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Years) != 2 || s.Years[0].Year != 2026 || s.NotInEUR != 1 {
		t.Fatalf("summary = %+v", s)
	}
	y26, y25 := s.Years[0], s.Years[1]
	if y26.Interest.Minor != 1650 || y26.Dividends.Minor != 850 || y26.Fees.Minor != 120 || y26.Gains.Minor != 4000 || y26.Disposals != 1 {
		t.Fatalf("2026 = %+v", y26)
	}
	if y25.Interest.Minor != 1000 || y25.Gains.Minor != 3000 || y25.Losses.Minor != 0 {
		t.Fatalf("2025 = %+v", y25)
	}
	if len(y26.Institutions) != 1 || y26.Institutions[0].Records != 4 || y26.Institutions[0].Fees.Minor != 120 {
		t.Fatalf("2026 institutions = %+v", y26.Institutions)
	}
}

// A price the person entered that covers today values a holding.
func TestPlanValuesHoldingsWithPrices(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.Now = func() time.Time { return time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC) }
	if _, err := a.Import("t.csv", []byte("date,asset,side,quantity,total_eur\n2026-01-05,EXC,buy,4,100.00\n"), ""); err != nil {
		t.Fatal(err)
	}
	if _, err := a.AddPrice(model.Price{Asset: "EXC", From: "2026-12-01", To: "2026-12-31", EUR: "30"}); err != nil {
		t.Fatal(err)
	}
	p, err := a.Plan(2026)
	if err != nil {
		t.Fatal(err)
	}
	h := p.Holdings[0]
	if h.Value == nil || h.Value.Minor != 12000 || h.Unrealised.Minor != 2000 || h.PriceID != "v1" {
		t.Fatalf("holding = %+v", h)
	}
}

// An account with balances gets an average balance and an effective rate:
// €10,000 all year and €100 interest is 1.00%.
func TestEffectiveInterestRate(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	csv := "date,description,amount,currency,institution,balance\n" +
		"2026-01-01,Deposit,10000.00,EUR,Savings,10000.00\n" +
		"2026-12-31,Interest payment,100.00,EUR,Savings,10100.00\n"
	if _, err := a.Import("savings.csv", []byte(csv), ""); err != nil {
		t.Fatal(err)
	}
	s, err := a.Summary()
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Years) != 1 || len(s.Years[0].Accounts) != 1 {
		t.Fatalf("accounts = %+v", s.Years)
	}
	acc := s.Years[0].Accounts[0]
	// 364 days at 10,000 and one at 10,100: average 10,000.27; 100 x 365 / sum = 1.00%.
	if acc.Days != 365 || acc.EffectiveRate != "1.00%" || acc.Interest.Minor != 10000 || acc.AverageBalance.Minor != 1000027 {
		t.Fatalf("account = %+v", acc)
	}
}
