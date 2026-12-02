package fx

import (
	"archive/zip"
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Synthetic rates in the ECB file's shape (trailing comma, N/A).
const sample = "Date,USD,JPY,CYP,\n" +
	"2026-01-05,1.1600,180.10,N/A,\n" +
	"2026-01-02,1.1500,179.00,N/A,\n" +
	"2025-12-31,1.1400,178.00,N/A,\n"

func zipped(t *testing.T, csv string) []byte {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("eurofxref-hist.csv")
	if err != nil {
		t.Fatal(err)
	}
	w.Write([]byte(csv))
	zw.Close()
	return buf.Bytes()
}

func TestRate(t *testing.T) {
	for _, raw := range [][]byte{[]byte(sample), zipped(t, sample)} {
		tab, err := Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		if tab.First != "2025-12-31" || tab.Last != "2026-01-05" || len(tab.SHA256) != 64 {
			t.Fatalf("table %+v", tab)
		}
		for _, c := range []struct{ cur, date, rate, on string }{
			{"USD", "2026-01-05", "1.1600", "2026-01-05"},
			{"usd", "2026-01-04", "1.1500", "2026-01-02"}, // Sunday: Friday's rate
			{"USD", "2026-01-01", "1.1400", "2025-12-31"}, // holiday
			{"JPY", "2026-01-12", "180.10", "2026-01-05"}, // 7 days after the last
		} {
			rate, on, err := tab.Rate(c.cur, c.date)
			if err != nil || rate != c.rate || on != c.on {
				t.Errorf("%s %s = %s on %s, %v", c.cur, c.date, rate, on, err)
			}
		}
		for _, c := range []struct{ cur, date string }{
			{"CYP", "2026-01-05"}, // N/A
			{"GBP", "2026-01-05"}, // not in the file
			{"USD", "2025-12-30"}, // before the file
			{"USD", "2026-01-13"}, // too far after
		} {
			if _, _, err := tab.Rate(c.cur, c.date); err == nil {
				t.Errorf("%s %s: want an error", c.cur, c.date)
			}
		}
	}
	for _, bad := range []string{"", "Day,USD\n2026-01-05,1.1\n", "Date,USD\n2026-01-05,1.1.1\n", "Date,USD\nsoon,1.1\n"} {
		if _, err := Parse([]byte(bad)); err == nil {
			t.Errorf("Parse(%q): want an error", bad)
		}
	}
}

// The ECB Data Portal's CSV (long format), as fetched from
// data-api.ecb.europa.eu/service/data/EXR/D.USD+GBP.EUR.SP00.A?format=csvdata.
func TestPortalCSV(t *testing.T) {
	csv := "\ufeffKEY,FREQ,CURRENCY,CURRENCY_DENOM,EXR_TYPE,EXR_SUFFIX,TIME_PERIOD,OBS_VALUE,OBS_STATUS,TITLE\n" +
		"EXR.D.GBP.EUR.SP00.A,D,GBP,EUR,SP00,A,2026-01-02,0.8500,A,\"Pound sterling/Euro, 2.15 pm\"\n" +
		"EXR.D.USD.EUR.SP00.A,D,USD,EUR,SP00,A,2026-01-02,1.1500,A,US dollar/Euro\n" +
		"EXR.D.USD.EUR.SP00.A,D,USD,EUR,SP00,A,2026-01-05,1.1600,A,US dollar/Euro\n" +
		"EXR.M.USD.EUR.SP00.A,M,USD,EUR,SP00,A,2026-01-01,9.9999,A,monthly: ignored\n"
	tab, err := Parse([]byte(csv))
	if err != nil {
		t.Fatal(err)
	}
	if tab.First != "2026-01-02" || tab.Last != "2026-01-05" || strings.Join(tab.Currencies(), ",") != "GBP,USD" {
		t.Fatalf("table %+v %v", tab, tab.Currencies())
	}
	if r, on, err := tab.Rate("USD", "2026-01-04"); err != nil || r != "1.1500" || on != "2026-01-02" {
		t.Fatalf("USD = %s on %s, %v", r, on, err)
	}
	if _, _, err := tab.Rate("GBP", "2026-01-05"); err != nil {
		t.Fatal(err)
	}
	if _, err := Parse([]byte("KEY,FREQ,CURRENCY,CURRENCY_DENOM,TIME_PERIOD,OBS_VALUE\nX,M,USD,EUR,2026-01,1\n")); err == nil {
		t.Fatal("a file with no daily rates must be refused")
	}
}

func TestFetch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ok" {
			http.NotFound(w, r)
			return
		}
		w.Write(zipped(t, sample))
	}))
	defer srv.Close()
	raw, err := Fetch(context.Background(), srv.Client(), srv.URL+"/ok")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Parse(raw); err != nil {
		t.Fatal(err)
	}
	if _, err := Fetch(context.Background(), srv.Client(), srv.URL+"/missing"); err == nil {
		t.Fatal("want an error for 404")
	}
}
