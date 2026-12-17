package app

import (
	"testing"
	"time"
)

// Staking rewards are received, not bought: they must not mark a holding as
// "bought in the last 4 weeks".
func TestPlanRecentIgnoresRewards(t *testing.T) {
	for _, c := range []struct {
		name, recent string
		want         int
	}{
		{"reward", "Reward", 0},
		{"purchase", "Buy", 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			a, err := Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer a.Close()
			a.Now = func() time.Time { return time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC) }
			csv := "Symbol,Type,Quantity,Price,Value,Fees,Date\n" +
				"ADA,Buy,10,€1.00,€10.00,€0.00,\"5 Jan 2026, 09:00:00\"\n" +
				"ADA," + c.recent + ",1,€1.00,€1.00,€0.00,\"10 Dec 2026, 09:00:00\"\n"
			if _, err := a.Import("crypto.csv", []byte(csv), ""); err != nil {
				t.Fatal(err)
			}
			p, err := a.Plan(2026)
			if err != nil {
				t.Fatal(err)
			}
			if len(p.Holdings) != 1 || len(p.Holdings[0].Lots) != 2 {
				t.Fatalf("holdings: %+v", p.Holdings)
			}
			if got := len(p.Holdings[0].Recent); got != c.want {
				t.Fatalf("recent lots = %d, want %d", got, c.want)
			}
		})
	}
}
