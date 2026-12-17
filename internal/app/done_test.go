package app

import (
	"slices"
	"testing"
)

func TestDoneWarnings(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	imp := func(name, rows string) {
		t.Helper()
		if _, err := a.Import(name, []byte("Symbol,Type,Quantity,Price,Value,Fees,Date\n"+rows), ""); err != nil {
			t.Fatal(err)
		}
	}
	imp("one.csv", "ADA,Reward,1,€1.00,€0.00,€0.00,\"5 Jan 2026, 09:00:00\"\n")
	const id = "crypto.rewards.2026"
	check := func(want []string) {
		t.Helper()
		got, err := a.DoneWarnings(2026)
		if err != nil || !slices.Equal(got, want) {
			t.Fatalf("done = %v (%v), want %v", got, err, want)
		}
	}
	check([]string{})
	if err := a.SetWarningDone(2026, "no.such.warning", true); err == nil {
		t.Fatal("marked a warning that does not exist")
	}
	if err := a.SetWarningDone(2026, id, true); err != nil {
		t.Fatal(err)
	}
	check([]string{id})
	// Another reward changes what the warning says, so it needs looking at again.
	imp("two.csv", "ADA,Reward,2,€1.00,€0.00,€0.00,\"6 Feb 2026, 09:00:00\"\n")
	check([]string{})
	if err := a.SetWarningDone(2026, id, true); err != nil {
		t.Fatal(err)
	}
	check([]string{id})
	if err := a.SetWarningDone(2026, id, false); err != nil {
		t.Fatal(err)
	}
	check([]string{})
}
