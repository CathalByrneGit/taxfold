package demo

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/juris/ie"
	"github.com/CathalByrneGit/taxfold/internal/web"
)

func newDemo(t *testing.T) http.Handler {
	t.Helper()
	h, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func call(h http.Handler, method, path, contentType string, body []byte) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func get(t *testing.T, h http.Handler, path string, v any) int {
	t.Helper()
	w := call(h, "GET", path, "", nil)
	if v != nil {
		if err := json.Unmarshal(w.Body.Bytes(), v); err != nil {
			t.Fatalf("GET %s: %d, not JSON: %v\n%.300s", path, w.Code, err, w.Body.String())
		}
	}
	return w.Code
}

func postJSON(h http.Handler, path string, body any) *httptest.ResponseRecorder {
	b, _ := json.Marshal(body)
	return call(h, "POST", path, "application/json", b)
}

// upload posts one file the way the Import page does.
func upload(t *testing.T, h http.Handler, name string, data []byte) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, err := mw.CreateFormFile("files", name)
	if err != nil {
		t.Fatal(err)
	}
	fw.Write(data)
	mw.Close()
	return call(h, "POST", "/api/import", mw.FormDataContentType(), buf.Bytes())
}

func report(t *testing.T, h http.Handler) *ie.Result {
	t.Helper()
	var res ie.Result
	if code := get(t, h, "/api/report?year=2026", &res); code != 200 {
		t.Fatalf("report: %d", code)
	}
	return &res
}

func figure(res *ie.Result, id string) (int64, bool) {
	for _, f := range res.Figures {
		if f.ID == id {
			return f.Amount.Minor, true
		}
	}
	return 0, false
}

func TestFigures(t *testing.T) {
	res := report(t, newDemo(t))
	want := map[string]int64{
		"interest.dirt_paid":      240,
		"interest.untaxed":        12000,
		"interest.untaxed.tax":    3960,
		"dividends.foreign.gross": 20000,
		"dividends.tax":           8000,
		"cgt.net":                 180000,
		"cgt.tax":                 17490,
		"funds.gains":             15000,
		"funds.gains.tax":         5700,
	}
	for id, cents := range want {
		got, ok := figure(res, id)
		if !ok {
			t.Errorf("%s: no such figure", id)
			continue
		}
		if got != cents {
			t.Errorf("%s = %d, want %d", id, got, cents)
		}
	}
}

func TestTasks(t *testing.T) {
	res := report(t, newDemo(t))
	var initial, deemed bool
	for _, task := range res.Tasks {
		if task.ID == "pay.cgt.initial" {
			initial = true
			if task.Due != "2026-12-15" {
				t.Errorf("pay.cgt.initial due %q, want 2026-12-15", task.Due)
			}
		}
	}
	// A deemed disposal in 2027 is a heads-up on the 2026 checklist.
	for _, f := range res.Flags {
		if strings.HasPrefix(f.ID, "fund.deemed.upcoming.") && strings.Contains(f.Message, "OLDER-DIST") && strings.Contains(f.Message, "2027-02-18") {
			deemed = true
		}
	}
	if !initial {
		t.Error("no pay.cgt.initial task")
	}
	if !deemed {
		t.Errorf("OLDER-DIST's deemed disposal on 2027-02-18 is not flagged: %+v", res.Flags)
	}
}

func TestStory(t *testing.T) {
	h := newDemo(t)
	var m web.Meta
	get(t, h, "/api/meta", &m)
	if m.Year != 2026 {
		t.Errorf("default year = %d, want 2026", m.Year)
	}
	if m.Queued != 1 {
		t.Errorf("queued = %d, want 1", m.Queued)
	}
	w := postJSON(h, "/api/query", map[string]string{"sql": "SELECT COUNT(*) FROM payments WHERE kind = 'unknown' AND amount_cents > 0 AND description LIKE '%E PERSON%'"})
	var q struct{ Rows [][]any }
	json.Unmarshal(w.Body.Bytes(), &q)
	if w.Code != 200 || len(q.Rows) != 1 || q.Rows[0][0] != float64(1) {
		t.Fatalf("unclassified incoming payment: %d %s", w.Code, w.Body.String())
	}
	// Raisin's "Deposit" row is left unclassified by the importer (as in
	// testdata/raisin_2026.csv), so it is the only other one.
	w = postJSON(h, "/api/query", map[string]string{"sql": "SELECT description FROM payments WHERE kind = 'unknown' AND amount_cents > 0 ORDER BY date"})
	json.Unmarshal(w.Body.Bytes(), &q)
	if len(q.Rows) != 2 || !strings.Contains(q.Rows[0][0].(string), "Deposit") || !strings.Contains(q.Rows[1][0].(string), "E PERSON") {
		t.Errorf("unclassified incoming payments: %s", w.Body.String())
	}
}

func TestSampleImport(t *testing.T) {
	h := newDemo(t)
	sample, err := os.ReadFile("files/sample-bunq.csv")
	if err != nil {
		t.Fatal(err)
	}
	if w := upload(t, h, "sample-bunq.csv", sample); w.Code != 200 {
		t.Fatalf("import: %d %s", w.Code, w.Body.String())
	}
	if got, _ := figure(report(t, h), "interest.untaxed"); got != 12321 {
		t.Errorf("interest.untaxed = %d, want 12321", got)
	}
	w := upload(t, h, "sample-bunq.csv", sample)
	if !strings.Contains(w.Body.String(), `"duplicate": true`) {
		t.Errorf("second import was not a duplicate: %s", w.Body.String())
	}
	if got, _ := figure(report(t, h), "interest.untaxed"); got != 12321 {
		t.Errorf("interest.untaxed after duplicate = %d, want 12321", got)
	}
}

func TestBadFiles(t *testing.T) {
	cases := map[string][]byte{
		"unrecognised.csv": []byte("colour,shape\nred,square\n"),
		"empty.csv":        {},
		"huge.csv":         append([]byte("date,description,amount,currency\n"), bytes.Repeat([]byte("2026-01-01,x,1.00,EUR\n"), 10<<20/22+1000)...),
	}
	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			h := newDemo(t)
			w := upload(t, h, name, data)
			if w.Code >= 500 {
				t.Fatalf("status %d: %s", w.Code, w.Body.String())
			}
			var out struct {
				Results []struct {
					OK      bool   `json:"ok"`
					Message string `json:"message"`
				}
				Error string
			}
			json.Unmarshal(w.Body.Bytes(), &out)
			refused := out.Error != "" || (len(out.Results) == 1 && !out.Results[0].OK && out.Results[0].Message != "")
			if !refused {
				t.Fatalf("expected the app's normal refusal, got %d %.300s", w.Code, w.Body.String())
			}
			if got, _ := figure(report(t, h), "cgt.tax"); got != 17490 {
				t.Errorf("report broke after a bad file: cgt.tax = %d", got)
			}
		})
	}
}

var blocked = []string{
	"/api/ask", "/api/ask/stream", "/api/review/suggest", "/api/settings/model",
	"/api/import/scan", "/api/backup",
	"/api/prices", "/api/prices/update", "/api/prices/shares", "/api/prices/shares/update",
}

func TestBlocked(t *testing.T) {
	h := newDemo(t)
	for _, p := range blocked {
		w := postJSON(h, p, map[string]string{})
		var e map[string]string
		json.Unmarshal(w.Body.Bytes(), &e)
		if w.Code != 400 || e["error"] != Unavailable {
			t.Errorf("POST %s: %d %s", p, w.Code, w.Body.String())
		}
	}
	if Unavailable != "This isn't available in the browser demo. Install taxfold to use it." {
		t.Errorf("unavailable message changed: %q", Unavailable)
	}
	for _, p := range []string{"/api/whatif", "/api/query", "/api/import", "/api/prices/manual"} {
		w := postJSON(h, p, map[string]string{})
		var e map[string]string
		json.Unmarshal(w.Body.Bytes(), &e)
		if e["error"] == Unavailable {
			t.Errorf("POST %s is blocked but must work", p)
		}
	}
}

func TestBlockRecoversPanics(t *testing.T) {
	h := Block(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") }))
	w := call(h, "GET", "/api/anything", "", nil)
	if w.Code != 500 {
		t.Fatalf("status %d, want 500", w.Code)
	}
}

// Every GET route the server registers must answer 200 with the parameters
// its page sends, or a clear 4xx. Never 500. Routes are read from the source
// so a new one cannot be forgotten.
func TestPagesLoad(t *testing.T) {
	h := newDemo(t)
	var hash string
	var files struct {
		Files []struct{ Hash string }
	}
	get(t, h, "/api/import", &files)
	if len(files.Files) > 0 {
		hash = files.Files[0].Hash
	}
	re := regexp.MustCompile(`HandleFunc\("GET (/api/[^"]*)"`)
	var routes []string
	for _, f := range []string{"../web/web.go", "../web/api.go"} {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range re.FindAllStringSubmatch(string(src), -1) {
			if m[1] != "/api/" {
				routes = append(routes, m[1])
			}
		}
	}
	if len(routes) < 20 {
		t.Fatalf("found only %d GET routes", len(routes))
	}
	extra := map[string]string{
		"/api/explain": "&id=cgt.tax",
		"/api/files":   "&hash=" + hash,
	}
	for _, r := range routes {
		w := call(h, "GET", r+"?year=2026"+extra[r], "", nil)
		if w.Code >= 500 {
			t.Errorf("GET %s: %d %.200s", r, w.Code, w.Body.String())
		} else if w.Code != 200 {
			t.Logf("GET %s: %d %.120s", r, w.Code, strings.TrimSpace(w.Body.String()))
		}
	}
}

func TestDownloads(t *testing.T) {
	h := newDemo(t)
	w := call(h, "GET", "/api/deadlines.ics", "", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "BEGIN:VCALENDAR") {
		t.Fatalf("calendar: %d %.100s", w.Code, w.Body.String())
	}
	w = call(h, "GET", "/api/evidence.zip?year=2026", "", nil)
	if w.Code != 200 {
		t.Fatalf("evidence: %d %.100s", w.Code, w.Body.String())
	}
	zr, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	sources := map[string][]byte{}
	for _, f := range zr.File {
		if strings.HasPrefix(f.Name, "sources/") {
			rc, _ := f.Open()
			sources[strings.TrimPrefix(f.Name, "sources/")], _ = io.ReadAll(rc)
			rc.Close()
		}
	}
	if len(sources) != 4 {
		t.Errorf("evidence pack holds %d source files, want the 4 imported ones", len(sources))
	}
	for _, name := range []string{"aib.csv", "raisin.csv", "broker.csv", "trades.csv"} {
		want, err := os.ReadFile("files/" + name)
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(want)
		got, ok := sources[hex.EncodeToString(sum[:])]
		if !ok {
			t.Errorf("%s is not in the evidence pack", name)
		} else if !bytes.Equal(got, want) {
			t.Errorf("%s changed in the evidence pack", name)
		}
	}
}

// Fetching exchange rates cannot work in a browser; the visitor is told so
// in the demo's words, not left with a bare network error.
func TestFetchingRatesIsUnavailable(t *testing.T) {
	h := newDemo(t)
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	mw.Close()
	w := call(h, "POST", "/api/settings/fx", mw.FormDataContentType(), buf.Bytes())
	if w.Code != 400 || !strings.Contains(w.Body.String(), Unavailable) {
		t.Fatalf("POST /api/settings/fx: %d %s", w.Code, w.Body.String())
	}
}
