// Package fx reads the European Central Bank's euro foreign exchange
// reference rates (the historical file, one row per business day) and looks
// up the rate for a date. Fetching is a separate, explicit step the person
// takes (AGENTS.md #8); the file is kept by SHA-256 as evidence.
package fx

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

// Source is the ECB's historical reference-rate file (CSV inside a zip).
const Source = "https://www.ecb.europa.eu/stats/eurofxref/eurofxref-hist.zip"

// Page explains the rates: published around 16:00 CET on TARGET business days.
const Page = "https://www.ecb.europa.eu/stats/policy_and_exchange_rates/euro_reference_exchange_rates/html/index.en.html"

// MaxLookback is how many days before a date a rate may come from, to cover
// weekends and holidays when the ECB publishes none.
const MaxLookback = 7

const maxFile = 32 << 20

// Table holds reference rates: units of a currency per one euro, as the
// ECB prints them (decimal text, never floats).
type Table struct {
	SHA256      string
	First, Last string // dates covered
	rates       map[string]map[string]string
}

// Parse reads the ECB file, zipped or as the CSV inside.
func Parse(raw []byte) (*Table, error) {
	sum := sha256.Sum256(raw)
	data := raw
	if bytes.HasPrefix(raw, []byte("PK")) {
		zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
		if err != nil {
			return nil, fmt.Errorf("ECB rates zip: %w", err)
		}
		var found bool
		for _, f := range zr.File {
			if !strings.HasSuffix(strings.ToLower(f.Name), ".csv") {
				continue
			}
			rc, err := f.Open()
			if err != nil {
				return nil, fmt.Errorf("ECB rates zip: %w", err)
			}
			data, err = io.ReadAll(io.LimitReader(rc, maxFile))
			rc.Close()
			if err != nil {
				return nil, fmt.Errorf("ECB rates zip: %w", err)
			}
			found = true
			break
		}
		if !found {
			return nil, fmt.Errorf("ECB rates zip has no CSV file")
		}
	}
	r := csv.NewReader(bytes.NewReader(data))
	r.FieldsPerRecord = -1
	rows, err := r.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("ECB rates: %w", err)
	}
	if len(rows) > 0 && len(rows[0]) > 0 {
		rows[0][0] = strings.TrimPrefix(rows[0][0], "\ufeff")
	}
	if len(rows) >= 2 && portalHeader(rows[0]) != nil {
		return parsePortal(rows, hex.EncodeToString(sum[:]))
	}
	if len(rows) < 2 || len(rows[0]) < 2 || strings.TrimSpace(rows[0][0]) != "Date" {
		return nil, fmt.Errorf("not an ECB reference-rate file: expected eurofxref-hist (first column Date) or an ECB Data Portal CSV (TIME_PERIOD, OBS_VALUE)")
	}
	header := rows[0]
	t := &Table{SHA256: hex.EncodeToString(sum[:]), rates: map[string]map[string]string{}}
	for i, row := range rows[1:] {
		date := strings.TrimSpace(row[0])
		if _, err := time.Parse("2006-01-02", date); err != nil {
			return nil, fmt.Errorf("ECB rates row %d: date %q", i+2, row[0])
		}
		day := map[string]string{}
		for j := 1; j < len(row) && j < len(header); j++ {
			cur, v := strings.ToUpper(strings.TrimSpace(header[j])), strings.TrimSpace(row[j])
			if cur == "" || v == "" || v == "N/A" {
				continue
			}
			if !plainDecimal(v) {
				return nil, fmt.Errorf("ECB rates row %d: %s rate %q", i+2, cur, v)
			}
			day[cur] = v
		}
		t.rates[date] = day
		if t.First == "" || date < t.First {
			t.First = date
		}
		if date > t.Last {
			t.Last = date
		}
	}
	return t, nil
}

// portalHeader finds the columns of an ECB Data Portal CSV
// (data-api.ecb.europa.eu, format=csvdata), or returns nil.
func portalHeader(h []string) map[string]int {
	idx := map[string]int{}
	for i, c := range h {
		idx[strings.ToUpper(strings.TrimSpace(c))] = i
	}
	for _, c := range []string{"CURRENCY", "CURRENCY_DENOM", "TIME_PERIOD", "OBS_VALUE"} {
		if _, ok := idx[c]; !ok {
			return nil
		}
	}
	return idx
}

// parsePortal reads the long format: one row per currency per day. Only
// daily euro reference rates are used (FREQ D, CURRENCY_DENOM EUR, EXR_TYPE
// SP00 where given).
func parsePortal(rows [][]string, sha string) (*Table, error) {
	idx := portalHeader(rows[0])
	get := func(row []string, col string) string {
		i, ok := idx[col]
		if !ok || i >= len(row) {
			return ""
		}
		return strings.TrimSpace(row[i])
	}
	t := &Table{SHA256: sha, rates: map[string]map[string]string{}}
	for i, row := range rows[1:] {
		if get(row, "CURRENCY_DENOM") != "EUR" || (get(row, "FREQ") != "" && get(row, "FREQ") != "D") ||
			(get(row, "EXR_TYPE") != "" && get(row, "EXR_TYPE") != "SP00") {
			continue
		}
		date, cur, v := get(row, "TIME_PERIOD"), strings.ToUpper(get(row, "CURRENCY")), get(row, "OBS_VALUE")
		if _, err := time.Parse("2006-01-02", date); err != nil {
			return nil, fmt.Errorf("ECB rates row %d: date %q", i+2, date)
		}
		if v == "" || v == "NaN" {
			continue
		}
		if !plainDecimal(v) {
			return nil, fmt.Errorf("ECB rates row %d: %s rate %q", i+2, cur, v)
		}
		if t.rates[date] == nil {
			t.rates[date] = map[string]string{}
		}
		t.rates[date][cur] = v
		if t.First == "" || date < t.First {
			t.First = date
		}
		if date > t.Last {
			t.Last = date
		}
	}
	if len(t.rates) == 0 {
		return nil, fmt.Errorf("the ECB Data Portal file has no daily euro reference rates")
	}
	return t, nil
}

// Currencies lists the currencies the table has a rate for, sorted.
func (t *Table) Currencies() []string {
	seen := map[string]bool{}
	for _, day := range t.rates {
		for c := range day {
			seen[c] = true
		}
	}
	out := make([]string, 0, len(seen))
	for c := range seen {
		out = append(out, c)
	}
	sort.Strings(out)
	return out
}

func plainDecimal(s string) bool {
	dot := false
	for i, r := range s {
		switch {
		case r >= '0' && r <= '9':
		case r == '.' && !dot && i > 0:
			dot = true
		default:
			return false
		}
	}
	return s != ""
}

// Rate returns units of cur per euro on date, or on the nearest earlier day
// with a rate (at most MaxLookback days before), and the date it is from.
func (t *Table) Rate(cur, date string) (rate, on string, err error) {
	cur = strings.ToUpper(cur)
	d, perr := time.Parse("2006-01-02", date)
	if perr != nil {
		return "", "", fmt.Errorf("date %q", date)
	}
	if t == nil || date < t.First || date > addDays(t.Last, MaxLookback) {
		return "", "", fmt.Errorf("no ECB rate for %s on %s: the rates file covers %s to %s", cur, date, t.firstOr(), t.lastOr())
	}
	for i := 0; i <= MaxLookback; i++ {
		on = d.AddDate(0, 0, -i).Format("2006-01-02")
		if r, ok := t.rates[on][cur]; ok {
			return r, on, nil
		}
	}
	return "", "", fmt.Errorf("no ECB rate for %s within %d days before %s", cur, MaxLookback, date)
}

func (t *Table) firstOr() string {
	if t == nil {
		return "-"
	}
	return t.First
}

func (t *Table) lastOr() string {
	if t == nil {
		return "-"
	}
	return t.Last
}

func addDays(date string, n int) string {
	d, _ := time.Parse("2006-01-02", date)
	return d.AddDate(0, 0, n).Format("2006-01-02")
}

// Fetch downloads the file from url (normally Source) with client.
func Fetch(ctx context.Context, client *http.Client, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "taxfold")
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch ECB rates: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetch ECB rates: %s", resp.Status)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxFile+1))
	if err != nil {
		return nil, fmt.Errorf("fetch ECB rates: %w", err)
	}
	if len(raw) > maxFile {
		return nil, fmt.Errorf("fetch ECB rates: file larger than %d MB", maxFile>>20)
	}
	return raw, nil
}
