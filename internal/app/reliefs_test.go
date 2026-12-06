package app

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
	"time"
)

func TestReliefsAddComputeAndEvidence(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.Now = func() time.Time { return time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC) }
	if err := a.SaveSettings(SettingsForm{PAYE: true, Marginal: "40"}); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []ReliefForm{
		{Year: 2026, Kind: "gym", Amount: "100"},
		{Year: 2026, Kind: "health"},
		{Year: 2026, Kind: "health", Amount: "-5"},
		{Year: 2026, Kind: "remote", HeatElec: "100"}, // no days
		{Year: 1999, Kind: "rent", Amount: "100"},
		{Year: 2026, Kind: "pension", Amount: "100", Age: 130},
	} {
		if _, err := a.AddRelief(bad, nil); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
	receipt := []byte("synthetic GP receipt, EXAMPLE CLINIC, 2026-03-02, 60.00\n")
	v, err := a.AddRelief(ReliefForm{Year: 2026, Kind: "health", Description: "GP visits", Amount: "1500", Refund: "200"},
		map[string][]byte{"dir/gp.txt": receipt})
	if err != nil || v.Relief == nil || len(v.Relief.Receipts) != 1 || v.Relief.Receipts[0].Name != "gp.txt" {
		t.Fatalf("add = %+v, %v", v, err)
	}
	if !strings.Contains(v.Summary, "health expenses: 1500 (GP visits), 1 receipt(s)") {
		t.Errorf("summary %q", v.Summary)
	}
	if _, err := a.AddRelief(ReliefForm{Year: 2026, Kind: "rent", Amount: "12000"}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := a.AddRelief(ReliefForm{Year: 2025, Kind: "rent", Amount: "12000"}, nil); err != nil {
		t.Fatal(err)
	}
	rv, err := a.Reliefs(2026)
	if err != nil {
		t.Fatal(err)
	}
	// Health: (1,500 - 200) at 20% = €260; rent credit capped at €1,000.
	if len(rv.Claims) != 2 || rv.Total.Minor != 26000+100000 || rv.ClaimBy != "2030-12-31" {
		t.Fatalf("reliefs = %+v", rv.Reliefs)
	}
	if len(rv.Years) != 5 || rv.Years[0] != 2026 || rv.Years[4] != 2022 {
		t.Errorf("years %v", rv.Years)
	}

	var buf bytes.Buffer
	if _, err := a.EvidencePack(2026, &buf); err != nil {
		t.Fatal(err)
	}
	files := readZip(t, buf.Bytes())
	sum := sha256.Sum256(receipt)
	if !bytes.Equal(files["receipts/"+hex.EncodeToString(sum[:])], receipt) {
		t.Error("receipt not in the evidence pack")
	}
	if !bytes.Contains(files["reliefs.json"], []byte(`"claim_by": "2030-12-31"`)) {
		t.Errorf("reliefs.json: %s", files["reliefs.json"])
	}

	// Removing a claim takes it out of the year, but it stays listed.
	if err := a.RemoveValue(v.ID); err != nil {
		t.Fatal(err)
	}
	if rv, _ = a.Reliefs(2026); rv.Total.Minor != 100000 {
		t.Errorf("after remove: %+v", rv.Reliefs)
	}
}
