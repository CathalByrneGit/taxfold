package app

import (
	"slices"
	"testing"
	"time"
)

func TestDoneFindings(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.Now = func() time.Time { return time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC) }
	csv := "date,description,amount,currency,institution\n"
	for _, m := range []string{"01", "02", "04", "05", "06", "07", "08", "09", "10", "11"} {
		csv += "2026-" + m + "-15,CARD PURCHASE,-10.00,EUR,Gap Bank\n"
	}
	if _, err := a.Import("gap.csv", []byte(csv), ""); err != nil {
		t.Fatal(err)
	}
	fs := a.Checks(2026).Findings
	if len(fs) == 0 {
		t.Fatal("fixture produced no finding")
	}
	id := fs[0].ID
	if err := a.SetFindingDone(2026, "no.such.finding", true); err == nil {
		t.Fatal("marked a finding that does not exist")
	}
	if err := a.SetFindingDone(2026, id, true); err != nil {
		t.Fatal(err)
	}
	if got := a.DoneFindings(2026); !slices.Equal(got, []string{id}) {
		t.Fatalf("done = %v", got)
	}
	if err := a.SetFindingDone(2026, id, false); err != nil {
		t.Fatal(err)
	}
	if got := a.DoneFindings(2026); len(got) != 0 {
		t.Fatalf("after undo, done = %v", got)
	}
}
