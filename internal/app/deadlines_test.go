package app

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CathalByrneGit/taxfold/internal/ingest"
	"github.com/CathalByrneGit/taxfold/internal/store/storetest"
)

func importFixtures(t *testing.T, a *App) {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join("..", "..", "testdata", "*.csv"))
	for _, f := range files {
		if _, err := a.Import(f, storetest.Fixture(t, filepath.Base(f)), ""); err != nil {
			t.Fatal(err)
		}
	}
}

func at(date string) func() time.Time {
	return func() time.Time { t, _ := time.Parse("2006-01-02", date); return t }
}

func TestDeadlines(t *testing.T) {
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	a.Now = at("2026-12-01")
	cal, err := a.Deadlines()
	if err != nil || cal.Deadlines == nil || len(cal.Deadlines) != 0 {
		t.Fatalf("empty profile: %+v, %v", cal, err)
	}

	importFixtures(t, a)
	cal, err = a.Deadlines()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Deadline{}
	for i, d := range cal.Deadlines {
		got[d.ID] = d
		if i > 0 && cal.Deadlines[i-1].Date > d.Date {
			t.Fatalf("not sorted at %d", i)
		}
	}
	f := ingest.Hash(storetest.Fixture(t, "funds_2026.csv"))[:12] + "-" // trade IDs are <file hash prefix>-<row>
	want := map[string]string{
		"file.cg1":               "2027-10-31", // 2026 CGT return
		"fund.deemed." + f + "1": "2027-10-31", // WORLD-DIST bought 2018: 8 years in 2026, declared with the 2026 return
		"deemed." + f + "2":      "2032-02-05", // WORLD-DIST bought 2024
		"deemed." + f + "1":      "2034-03-12", // the 2018 lot again, at 16 years
		"deemed." + f + "5":      "2034-04-20", // EURO-BOND bought 2026
	}
	for id, date := range want {
		d, ok := got[id]
		if !ok {
			t.Errorf("missing %s; have %v", id, keys(got))
			continue
		}
		if d.Date != date || d.Past {
			t.Errorf("%s: date %s past %v, want %s", id, d.Date, d.Past, date)
		}
	}
	if _, ok := got["deemed."+f+"3"]; ok {
		t.Error("TBILL-ACC was sold in full and must not get a deemed disposal")
	}
	if got["file.cg1"].Source == "" || cal.Notice == "" {
		t.Error("deadlines need a source and the notice")
	}

	a.Now = at("2027-11-01")
	cal, _ = a.Deadlines()
	for _, d := range cal.Deadlines {
		if d.Past != (d.Date < "2027-11-01") {
			t.Errorf("%s %s: past = %v", d.ID, d.Date, d.Past)
		}
	}

	var buf bytes.Buffer
	if err := cal.ICS(&buf, time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(buf.String(), "BEGIN:VEVENT"); n != len(cal.Deadlines) {
		t.Fatalf("ics has %d events, want %d", n, len(cal.Deadlines))
	}
	if !strings.Contains(buf.String(), "UID:file.cg1.2026@taxfold") {
		t.Error("UIDs must be stable per task and year")
	}
}

func keys(m map[string]Deadline) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}
