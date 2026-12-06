package app

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestDocuments(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.Now = func() time.Time { return time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC) }

	var full, late strings.Builder
	full.WriteString("date,description,amount,currency,institution\n")
	late.WriteString("date,description,amount,currency,institution\n")
	for m := 1; m <= 12; m++ {
		fmt.Fprintf(&full, "2025-%02d-15,CARD PURCHASE,-10.00,EUR,Full Bank\n", m)
		if m >= 6 {
			fmt.Fprintf(&late, "2025-%02d-15,CARD PURCHASE,-10.00,EUR,Late Bank\n", m)
		}
	}
	files := map[string]string{
		"full.csv":   full.String(),
		"late.csv":   late.String(),
		"one.csv":    "date,description,amount,currency,institution\n2025-04-01,INTEREST,1.00,EUR,One Bank\n",
		"trades.csv": "date,asset,side,quantity,total_eur\n2025-03-01,GAIN,buy,1,100.00\n",
	}
	for name, raw := range files {
		if _, err := a.Import(name, []byte(raw), ""); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}

	d := a.Documents(2025)
	got := map[string]DocumentDue{}
	for _, it := range d.Items {
		got[it.Institution+"|"+it.Document] = it
	}
	stmt := bankDocs[0].doc
	for _, c := range []struct{ key, status, detail string }{
		{"Other (Full Bank)|" + stmt, "covered", ""},
		{"Other (Late Bank)|" + stmt, "gaps", "start on 2025-06-15"},
		{"Other (One Bank)|" + stmt, "unchecked", "too few"},
	} {
		it, ok := got[c.key]
		if !ok {
			t.Errorf("missing %s in %+v", c.key, d.Items)
			continue
		}
		if it.Status != c.status || !strings.Contains(it.Detail, c.detail) {
			t.Errorf("%s: status %q detail %q, want %q containing %q", c.key, it.Status, it.Detail, c.status, c.detail)
		}
	}
	// Documents the files cannot vouch for are always "get".
	var broker bool
	for _, it := range d.Items {
		if strings.Contains(it.Document, "broker's annual statement") {
			broker = true
			if it.Status != "get" {
				t.Errorf("broker statement status %q, want get", it.Status)
			}
		}
	}
	if !broker {
		t.Errorf("no broker statement for hand-entered trades: %+v", d.Items)
	}
	if d.Notice == "" || d.Year != 2025 {
		t.Errorf("year %d notice %q", d.Year, d.Notice)
	}

	// A year with nothing imported still lists the institutions, as "get".
	for _, it := range a.Documents(2024).Items {
		if it.Status != "get" {
			t.Errorf("2024 %s: %q, want get", it.Institution, it.Status)
		}
	}
}
