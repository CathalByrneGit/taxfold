package ie

import (
	"strings"
	"testing"
)

func relief(t *testing.T, r *Reliefs, kind string) ReliefLine {
	t.Helper()
	for _, l := range r.Lines {
		if l.Kind == kind {
			return l
		}
	}
	t.Fatalf("no %s line in %+v", kind, r.Lines)
	return ReliefLine{}
}

func TestReliefsWorkedExamples(t *testing.T) {
	entries := []ReliefEntry{
		// Revenue's remote working example (Jane): €1,890 of bills, 50 days, no
		// employer payment: €1,890 x 50 / 365 = €258.90; 30% = €77.67; at 40%, €31.07.
		{ID: "v1", Kind: ReliefRemote, HeatElec: 140000, Broadband: 49000, Days: 50},
		// Health: €1,000 other + €500 non-routine dental - €200 refunded = €1,300 at 20% = €260.
		{ID: "v2", Kind: ReliefHealth, Amount: 100000},
		{ID: "v3", Kind: ReliefHealth, Amount: 50000, Dental: true, Refund: 20000},
		// Tuition (Revenue's example 2 with the 2026 disregard): €8,500 capped at
		// €7,000, less €2,350 = €4,650 at 20% = €930.
		{ID: "v4", Kind: ReliefTuition, Amount: 850000},
		// Pension (Revenue's example): at 42 on €40,000, relief up to 25% = €10,000;
		// €12,000 paid leaves €2,000 unrelieved this year.
		{ID: "v5", Kind: ReliefPension, Amount: 1200000, Age: 42, Earnings: 4000000},
		// Rent: €6,000 at 20% = €1,200, capped at €1,000.
		{ID: "v6", Kind: ReliefRent, Amount: 600000},
		{ID: "v7", Kind: ReliefFlatRate, Amount: 12700},
	}
	r, err := ComputeReliefs(2026, entries, 4000, "2026-12-06")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		kind           string
		allowed, saved int64
	}{
		{ReliefRemote, 7767, 3107},
		{ReliefHealth, 130000, 26000},
		{ReliefTuition, 465000, 93000},
		{ReliefPension, 1000000, 400000},
		{ReliefRent, 600000, 100000},
		{ReliefFlatRate, 12700, 5080},
	} {
		l := relief(t, r, c.kind)
		if l.Allowed.Minor != c.allowed || l.Saving.Minor != c.saved {
			t.Errorf("%s: allowed %d saved %d, want %d %d", c.kind, l.Allowed.Minor, l.Saving.Minor, c.allowed, c.saved)
		}
		if l.Form12 == "" || len(l.Entries) == 0 {
			t.Errorf("%s: needs a Form 12 panel and its entries", c.kind)
		}
	}
	if !strings.Contains(strings.Join(relief(t, r, ReliefPension).Detail, " "), "carried forward") {
		t.Error("the pension excess must be explained")
	}
	if r.ClaimBy != "2030-12-31" || r.Expired {
		t.Errorf("claim by %s expired %v", r.ClaimBy, r.Expired)
	}
}

// The rent credit cap, below, on and above (€5,000 of rent gives exactly €1,000),
// and for a jointly assessed couple.
func TestRentCreditBoundary(t *testing.T) {
	for _, c := range []struct {
		rent   int64
		joint  bool
		credit int64
	}{
		{499995, false, 99999}, {500000, false, 100000}, {500005, false, 100000},
		{999995, true, 199999}, {1000000, true, 200000}, {1200000, true, 200000},
	} {
		r, _ := ComputeReliefs(2026, []ReliefEntry{{ID: "x", Kind: ReliefRent, Amount: c.rent, Joint: c.joint}}, 0, "2026-12-06")
		if got := relief(t, r, ReliefRent).Saving.Minor; got != c.credit {
			t.Errorf("rent %d joint %v: credit %d, want %d", c.rent, c.joint, got, c.credit)
		}
	}
}

// Tuition: the disregard is taken once, part-time only when no course is
// full-time; fees at or below it give nothing.
func TestTuitionDisregard(t *testing.T) {
	for _, c := range []struct {
		name    string
		entries []ReliefEntry
		allowed int64
	}{
		{"at the disregard", []ReliefEntry{{Kind: ReliefTuition, Amount: 235000}}, 0},
		{"one cent above", []ReliefEntry{{Kind: ReliefTuition, Amount: 235001}}, 1},
		{"part-time only", []ReliefEntry{{Kind: ReliefTuition, Amount: 350000, PartTime: true}}, 350000 - 117500},
		// Revenue's example 3 with 2026 figures: €9,000 full-time (capped €7,000) and €3,500 part-time, one full-time disregard.
		{"two students", []ReliefEntry{{Kind: ReliefTuition, Amount: 900000}, {Kind: ReliefTuition, Amount: 350000, PartTime: true}}, 1050000 - 235000},
	} {
		r, _ := ComputeReliefs(2026, c.entries, 0, "2026-12-06")
		if got := relief(t, r, ReliefTuition).Allowed.Minor; got != c.allowed {
			t.Errorf("%s: allowed %d, want %d", c.name, got, c.allowed)
		}
	}
}

// Pension age bands at each birthday boundary, and the earnings cap.
func TestPensionBands(t *testing.T) {
	for _, c := range []struct {
		age      int
		earnings int64
		limit    int64
	}{
		{29, 10000000, 1500000}, {30, 10000000, 2000000}, {39, 10000000, 2000000}, {40, 10000000, 2500000},
		{50, 10000000, 3000000}, {55, 10000000, 3500000}, {60, 10000000, 4000000},
		{60, 11500000, 4600000}, {60, 15000000, 4600000}, // earnings counted up to €115,000
	} {
		r, _ := ComputeReliefs(2026, []ReliefEntry{{Kind: ReliefPension, Amount: 99999999, Age: c.age, Earnings: c.earnings}}, 4000, "2026-12-06")
		if got := relief(t, r, ReliefPension).Allowed.Minor; got != c.limit {
			t.Errorf("age %d earnings %d: limit %d, want %d", c.age, c.earnings, got, c.limit)
		}
	}
}

func TestReliefsFlags(t *testing.T) {
	// Highest rate unknown: no saving for marginal-rate reliefs, and a flag.
	r, _ := ComputeReliefs(2026, []ReliefEntry{{Kind: ReliefFlatRate, Amount: 12700}}, 0, "2026-12-06")
	if relief(t, r, ReliefFlatRate).Saving.Minor != 0 || len(r.Flags) == 0 {
		t.Error("unknown marginal rate must be flagged, not guessed")
	}
	// The four-year rule: 2026 claims close on 31 December 2030.
	if r, _ := ComputeReliefs(2026, nil, 0, "2030-12-31"); r.Expired {
		t.Error("31 December 2030 is still in time")
	}
	if r, _ := ComputeReliefs(2026, nil, 0, "2031-01-01"); !r.Expired || len(r.Flags) == 0 {
		t.Error("2031 is too late for 2026")
	}
	// A year without sourced rates lists nothing worked out.
	r, _ = ComputeReliefs(2027, []ReliefEntry{{Kind: ReliefRent, Amount: 100}}, 0, "2027-06-01")
	if len(r.Lines) != 0 || len(r.Flags) == 0 {
		t.Errorf("2027: %+v", r)
	}
}
