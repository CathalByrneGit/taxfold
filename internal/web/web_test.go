package web

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/app"
	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/pdf/pdftest"
)

func setup(t *testing.T) (*Server, http.Handler) {
	t.Helper()
	a, err := app.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	s, err := New(a)
	if err != nil {
		t.Fatal(err)
	}
	return s, s.Handler()
}

func do(h http.Handler, req *http.Request) *httptest.ResponseRecorder {
	if req.Host == "" || req.Host == "example.com" {
		req.Host = "127.0.0.1:8765"
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func authed(s *Server, req *http.Request) *http.Request {
	req.AddCookie(&http.Cookie{Name: cookieName, Value: s.Token()})
	return req
}

func TestAuthAndHostChecks(t *testing.T) {
	s, h := setup(t)
	if w := do(h, httptest.NewRequest("GET", "/classic/", nil)); w.Code != http.StatusUnauthorized {
		t.Fatalf("no token: got %d", w.Code)
	}
	w := do(h, httptest.NewRequest("GET", "/?token="+s.Token(), nil))
	if w.Code != http.StatusSeeOther || !strings.Contains(w.Header().Get("Set-Cookie"), cookieName) {
		t.Fatalf("token login: code %d cookie %q", w.Code, w.Header().Get("Set-Cookie"))
	}
	req := authed(s, httptest.NewRequest("GET", "/classic/", nil))
	req.Host = "evil.example:8765"
	if w := do(h, req); w.Code != http.StatusForbidden {
		t.Fatalf("non-loopback host: got %d", w.Code)
	}
	post := authed(s, httptest.NewRequest("POST", "/classic/review/apply", nil))
	post.Header.Set("Origin", "http://evil.example")
	if w := do(h, post); w.Code != http.StatusForbidden {
		t.Fatalf("cross-origin POST: got %d", w.Code)
	}
}

func TestImportAndDashboard(t *testing.T) {
	s, h := setup(t)
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for _, name := range []string{"aib_2026.csv", "trades_2026.csv"} {
		raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		fw, _ := mw.CreateFormFile("files", name)
		fw.Write(raw)
	}
	mw.Close()
	req := authed(s, httptest.NewRequest("POST", "/classic/import", &body))
	req.Header.Set("Content-Type", mw.FormDataContentType())
	w := do(h, req)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "aib, 4 records") {
		t.Fatalf("import: %d %s", w.Code, w.Body.String())
	}

	w = do(h, authed(s, httptest.NewRequest("GET", "/classic/?year=2026", nil)))
	page := w.Body.String()
	for _, want := range []string{"File your 2026 CGT return", "Chargeable gains", "Not tax advice", "Explain"} {
		if !strings.Contains(page, want) {
			t.Errorf("dashboard missing %q", want)
		}
	}

	w = do(h, authed(s, httptest.NewRequest("GET", "/classic/explain?year=2026&id=cgt.gains", nil)))
	if !strings.Contains(w.Body.String(), "trades_2026.csv") {
		t.Error("explain page should name the source file")
	}

	w = do(h, authed(s, httptest.NewRequest("GET", "/api/report?year=2026", nil)))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"jurisdiction": "IE"`) {
		t.Fatalf("api: %d", w.Code)
	}
}

func TestDeadlinesPageAndCalendar(t *testing.T) {
	s, h := setup(t)
	if _, err := s.a.Import("funds.csv", mustRead(t, "funds_2026.csv"), ""); err != nil {
		t.Fatal(err)
	}
	w := do(h, authed(s, httptest.NewRequest("GET", "/classic/deadlines", nil)))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "deemed disposal") || !strings.Contains(w.Body.String(), `href="/classic/deadlines.ics"`) {
		t.Fatalf("deadlines page: %d\n%s", w.Code, w.Body.String())
	}
	w = do(h, authed(s, httptest.NewRequest("GET", "/classic/deadlines.ics", nil)))
	if w.Code != http.StatusOK || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/calendar") ||
		!strings.Contains(w.Header().Get("Content-Disposition"), "taxfold-deadlines.ics") || !strings.HasPrefix(w.Body.String(), "BEGIN:VCALENDAR\r\n") {
		t.Fatalf("calendar: %d %v", w.Code, w.Header())
	}
}

func mustRead(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestChecksPage(t *testing.T) {
	s, h := setup(t)
	w := do(h, authed(s, httptest.NewRequest("GET", "/classic/checks?year=2026", nil)))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "No records in 2026") {
		t.Fatalf("empty checks page: %d", w.Code)
	}
	if _, err := s.a.Import("revolut.csv", mustRead(t, "revolut_2026.csv"), ""); err != nil {
		t.Fatal(err)
	}
	w = do(h, authed(s, httptest.NewRequest("GET", "/classic/checks?year=2026", nil)))
	body := w.Body.String()
	if w.Code != http.StatusOK || !strings.Contains(body, "Things to look at") || !strings.Contains(body, "has no matching payment") || !strings.Contains(body, "Show record") {
		t.Fatalf("checks page: %d\n%s", w.Code, body)
	}
}

// multipartPost builds a POST with form fields and optional files.
func multipartPost(t *testing.T, s *Server, path string, fields map[string]string, files map[string][]byte) *http.Request {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for k, v := range fields {
		mw.WriteField(k, v)
	}
	for name, raw := range files {
		field, filename, _ := strings.Cut(name, ":")
		fw, _ := mw.CreateFormFile(field, filename)
		fw.Write(raw)
	}
	mw.Close()
	req := authed(s, httptest.NewRequest("POST", path, &body))
	req.Header.Set("Content-Type", mw.FormDataContentType())
	return req
}

func TestFormatsPage(t *testing.T) {
	s, h := setup(t)
	spec := string(mustRead(t, filepath.Join("mappings", "examplebank.json")))
	sample := mustRead(t, filepath.Join("mappings", "examplebank_2026.csv"))

	// Before a mapping, importing the file fails and points to Formats.
	w := do(h, multipartPost(t, s, "/classic/import", nil, map[string][]byte{"files:examplebank_2026.csv": sample}))
	if !strings.Contains(w.Body.String(), `href="/classic/formats"`) {
		t.Fatalf("import error should link to Formats:\n%s", w.Body.String())
	}

	w = do(h, authed(s, httptest.NewRequest("GET", "/classic/formats", nil)))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "None yet") {
		t.Fatalf("formats page: %d", w.Code)
	}

	w = do(h, multipartPost(t, s, "/classic/formats", map[string]string{"spec": spec, "action": "test"}, map[string][]byte{"sample:examplebank_2026.csv": sample}))
	body := w.Body.String()
	if !strings.Contains(body, "Every row read") || !strings.Contains(body, "CREDIT INTEREST") || !strings.Contains(body, `name="sample_b64"`) {
		t.Fatalf("test result:\n%s", body)
	}
	if len(s.a.Mappings()) != 0 {
		t.Fatal("testing must not save")
	}

	// Save using the sample carried from the test, without attaching it again.
	b64 := base64.StdEncoding.EncodeToString(sample)
	w = do(h, multipartPost(t, s, "/classic/formats", map[string]string{"spec": spec, "action": "save", "sample_b64": b64, "sample_name": "examplebank_2026.csv"}, nil))
	if !strings.Contains(w.Body.String(), "Saved examplebank") || len(s.a.Mappings()) != 1 {
		t.Fatalf("save:\n%s", w.Body.String())
	}
	w = do(h, authed(s, httptest.NewRequest("GET", "/classic/import", nil)))
	if !strings.Contains(w.Body.String(), "examplebank") || !strings.Contains(w.Body.String(), ">yours<") {
		t.Fatal("import page should list the saved format as yours")
	}

	// Saving without any sample is refused with a plain message.
	w = do(h, multipartPost(t, s, "/classic/formats", map[string]string{"spec": spec, "action": "save"}, nil))
	if !strings.Contains(w.Body.String(), "attach a sample file") {
		t.Fatalf("no sample:\n%s", w.Body.String())
	}

	req := authed(s, httptest.NewRequest("POST", "/classic/formats/remove", strings.NewReader("name=examplebank")))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if w := do(h, req); w.Code != http.StatusSeeOther || len(s.a.Mappings()) != 0 {
		t.Fatalf("remove: %d", w.Code)
	}
}

func TestModelSettingsAndSuggestion(t *testing.T) {
	s, h := setup(t)
	sample := mustRead(t, filepath.Join("mappings", "examplebank_2026.csv"))
	spec := mustRead(t, filepath.Join("mappings", "examplebank.json"))

	// Off: the preview still shows the redacted sample, and says why it cannot be sent.
	w := do(h, multipartPost(t, s, "/classic/formats", map[string]string{"action": "preview"}, map[string][]byte{"sample:examplebank_2026.csv": sample}))
	body := w.Body.String()
	if !strings.Contains(body, "Cannot send") || !strings.Contains(body, "EXAMPLE EMPLOYER LTD") || strings.Contains(body, "IE00EXMP") || strings.Contains(body, `value="suggest"`) {
		t.Fatalf("preview while off:\n%s", body)
	}

	requests := 0
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		b, _ := io.ReadAll(r.Body)
		if strings.Contains(string(b), "IE00EXMP") {
			t.Error("unredacted account number sent")
		}
		out, _ := json.Marshal(map[string]any{"message": map[string]string{"content": string(spec)}})
		w.Write(out)
	}))
	defer fake.Close()

	form := "model_enabled=on&model_provider=ollama&model_name=fake&model_endpoint=" + url.QueryEscape(fake.URL)
	req := authed(s, httptest.NewRequest("POST", "/classic/settings/model", strings.NewReader(form)))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if w := do(h, req); w.Code != http.StatusSeeOther {
		t.Fatalf("save model settings: %d %s", w.Code, w.Body.String())
	}
	w = do(h, authed(s, httptest.NewRequest("GET", "/classic/settings", nil)))
	if !strings.Contains(w.Body.String(), "on this computer") {
		t.Fatal("settings should show the model is on and local")
	}

	w = do(h, multipartPost(t, s, "/classic/formats", map[string]string{"action": "preview"}, map[string][]byte{"sample:examplebank_2026.csv": sample}))
	if body := w.Body.String(); !strings.Contains(body, `value="suggest"`) || !strings.Contains(body, "What would be sent") || requests != 0 {
		t.Fatalf("preview: requests=%d\n%s", requests, body)
	}
	b64 := base64.StdEncoding.EncodeToString(sample)
	w = do(h, multipartPost(t, s, "/classic/formats", map[string]string{"action": "suggest", "sample_b64": b64, "sample_name": "examplebank_2026.csv"}, nil))
	body = w.Body.String()
	if requests != 1 || !strings.Contains(body, "Sent 5 rows to fake") || !strings.Contains(body, "Every row read") || !strings.Contains(body, "&#34;examplebank&#34;") {
		t.Fatalf("suggest: requests=%d\n%s", requests, body)
	}
	if len(s.a.S.ModelCalls()) != 1 || len(s.a.Mappings()) != 0 {
		t.Fatal("a suggestion is logged and never saved")
	}
}

func TestReviewSuggestKinds(t *testing.T) {
	s, h := setup(t)
	if _, err := s.a.Import("raisin.csv", mustRead(t, "raisin_2026.csv"), ""); err != nil {
		t.Fatal(err)
	}
	var target string
	for _, r := range s.a.S.Records() {
		if r.Kind == "unknown" {
			target = r.ID
		}
	}
	reply, _ := json.Marshal(map[string]any{"suggestions": []map[string]string{{"id": target, "kind": "transfer", "reason": "moved to savings"}}})
	requests := 0
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		out, _ := json.Marshal(map[string]any{"message": map[string]string{"content": string(reply)}})
		w.Write(out)
	}))
	defer fake.Close()
	if err := s.a.SetModel(model.ModelSettings{Enabled: true, Provider: "ollama", Name: "fake", Endpoint: fake.URL}); err != nil {
		t.Fatal(err)
	}
	w := do(h, authed(s, httptest.NewRequest("GET", "/classic/review?year=2026", nil)))
	if !strings.Contains(w.Body.String(), "Ask my model to suggest kinds") {
		t.Fatalf("review page:\n%s", w.Body.String())
	}
	post := func(action string) string {
		req := authed(s, httptest.NewRequest("POST", "/classic/review/suggest", strings.NewReader("year=2026&action="+action)))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		return do(h, req).Body.String()
	}
	if body := post("preview"); !strings.Contains(body, "What would be sent") || requests != 0 {
		t.Fatalf("preview: requests=%d\n%s", requests, body)
	}
	body := post("send")
	if requests != 1 || !strings.Contains(body, "Queued 1 suggestion") || !strings.Contains(body, "llm:fake") || !strings.Contains(body, "moved to savings") {
		t.Fatalf("send: requests=%d\n%s", requests, body)
	}
	if r, _ := s.a.S.Record(target); r.Kind != "unknown" {
		t.Fatal("suggestion applied without the person")
	}
}

func TestImportScannedPDF(t *testing.T) {
	s, h := setup(t)
	scan := pdftest.Build([]pdftest.Page{{Image: pdftest.Sample(40, 50, 10), Encoding: pdftest.JPEG}}, pdftest.Options{})
	reply := `{"institution":"Example Bank","currency":"EUR","opening_balance":"10.00","closing_balance":"7.50",
		"rows":[{"page":1,"date":"2026-04-02","description":"EXAMPLE CAFE","amount":"-2.50"}]}`
	requests := 0
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		out, _ := json.Marshal(map[string]any{"message": map[string]string{"content": reply}})
		w.Write(out)
	}))
	defer fake.Close()

	w := do(h, authed(s, httptest.NewRequest("GET", "/classic/import", nil)))
	if !strings.Contains(w.Body.String(), "turn on model suggestions") {
		t.Fatal("with models off, the Import page should explain how to enable scans")
	}
	if err := s.a.SetModel(model.ModelSettings{Enabled: true, Provider: "ollama", Name: "fake-vision", Endpoint: fake.URL}); err != nil {
		t.Fatal(err)
	}
	w = do(h, multipartPost(t, s, "/classic/import/scan", map[string]string{"action": "preview"}, map[string][]byte{"pdf:march.pdf": scan}))
	body := w.Body.String()
	if !strings.Contains(body, "What would be sent") || !strings.Contains(body, "cannot be redacted") || requests != 0 {
		t.Fatalf("preview: requests=%d\n%s", requests, body)
	}
	b64 := base64.StdEncoding.EncodeToString(scan)
	w = do(h, multipartPost(t, s, "/classic/import/scan", map[string]string{"action": "send", "pdf_b64": b64, "pdf_name": "march.pdf"}, nil))
	body = w.Body.String()
	if requests != 1 || !strings.Contains(body, "equals the closing balance") || !strings.Contains(body, "Import these rows") || len(s.a.S.Files()) != 0 {
		t.Fatalf("send: requests=%d\n%s", requests, body)
	}
	i := strings.Index(body, `name="csv_b64" value="`) + len(`name="csv_b64" value="`)
	csvB64 := body[i : i+strings.IndexByte(body[i:], '"')]
	form := "csv_name=march.extracted.csv&csv_b64=" + url.QueryEscape(csvB64)

	req := authed(s, httptest.NewRequest("POST", "/classic/import/scan/csv", strings.NewReader(form)))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w = do(h, req)
	if !strings.Contains(w.Header().Get("Content-Disposition"), "march.extracted.csv") || !strings.Contains(w.Body.String(), "EXAMPLE CAFE,-2.50,EUR") {
		t.Fatalf("download: %v\n%s", w.Header(), w.Body.String())
	}
	req = authed(s, httptest.NewRequest("POST", "/classic/import/scan/rows", strings.NewReader(form)))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if w = do(h, req); w.Code != http.StatusSeeOther {
		t.Fatalf("import rows: %d %s", w.Code, w.Body.String())
	}
	recs := s.a.S.Records()
	if len(recs) != 1 || recs[0].Profile != "extracted" || recs[0].Institution != "Example Bank" {
		t.Fatalf("records = %+v", recs)
	}
}

func TestExchangeRates(t *testing.T) {
	s, h := setup(t)
	w := do(h, authed(s, httptest.NewRequest("GET", "/classic/settings", nil)))
	if !strings.Contains(w.Body.String(), "No exchange rates yet") || !strings.Contains(w.Body.String(), "Fetch rates from the ECB") {
		t.Fatalf("settings before:\n%s", w.Body.String())
	}
	fetched := 0
	ecb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fetched++
		w.Write([]byte("Date,USD,\n2026-01-07,1.2000,\n"))
	}))
	defer ecb.Close()
	s.a.HTTP, s.a.FXSource = ecb.Client(), ecb.URL+"/eurofxref-hist.zip"

	// A file chosen: used instead, nothing fetched. A bad one is refused.
	w = do(h, multipartPost(t, s, "/classic/settings/fx", nil, map[string][]byte{"rates:rates.csv": []byte("nonsense")}))
	if loc := w.Header().Get("Location"); w.Code != http.StatusSeeOther || !strings.Contains(loc, "not+updated") || fetched != 0 {
		t.Fatalf("bad upload: %d %s fetched=%d", w.Code, loc, fetched)
	}
	w = do(h, multipartPost(t, s, "/classic/settings/fx", nil, nil))
	if w.Code != http.StatusSeeOther || fetched != 1 {
		t.Fatalf("fetch: %d fetched=%d", w.Code, fetched)
	}
	w = do(h, authed(s, httptest.NewRequest("GET", "/classic/settings", nil)))
	if !strings.Contains(w.Body.String(), "ECB reference rates 2026-01-07 to 2026-01-07") || !strings.Contains(w.Body.String(), "Update rates from the ECB") {
		t.Fatalf("settings after:\n%s", w.Body.String())
	}
}

func TestValuesPage(t *testing.T) {
	s, h := setup(t)
	form := func(path, body string) *httptest.ResponseRecorder {
		req := authed(s, httptest.NewRequest("POST", path, strings.NewReader(body)))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		return do(h, req)
	}
	w := form("/classic/values/price", "asset=dot&eur=5.53&from=2026-01-01&to=2026-01-31&note=app")
	if loc := w.Header().Get("Location"); w.Code != http.StatusSeeOther || !strings.Contains(loc, "Added+v1") {
		t.Fatalf("add price: %d %s", w.Code, loc)
	}
	w = form("/classic/values/reorg", "date=2026-11-17&from=OLDCO&to=NEWCO&qty=0.5")
	if loc := w.Header().Get("Location"); !strings.Contains(loc, "Not+added") {
		t.Fatalf("reorg without a value: %s", loc)
	}
	if w = form("/classic/values/reorg", "date=2026-11-17&from=OLDCO&to=NEWCO&qty=0.5&new_value=30&cash=90"); !strings.Contains(w.Header().Get("Location"), "Added+v2") {
		t.Fatalf("add reorg: %s", w.Header().Get("Location"))
	}
	if w = form("/classic/values/remove", "id=v1"); !strings.Contains(w.Header().Get("Location"), "Removed+v1") {
		t.Fatalf("remove: %s", w.Header().Get("Location"))
	}
	body := do(h, authed(s, httptest.NewRequest("GET", "/classic/values", nil))).Body.String()
	for _, want := range []string{"DOT at €5.53 each, 2026-01-01 to 2026-01-31 (app)", "OLDCO on 2026-11-17", "Removed 20", "Stop using", "Settle it"} {
		if !strings.Contains(body, want) {
			t.Errorf("values page lacks %q", want)
		}
	}
	// The rewards decision is a setting.
	w = form("/classic/settings", "rewards_income=yes&paye_income=55%2C000")
	if w.Code != http.StatusSeeOther || s.a.S.Settings().RewardsIncome != model.Yes || s.a.S.Settings().PAYEIncomeCents != 5500000 {
		t.Fatalf("rewards setting: %d %q", w.Code, s.a.S.Settings().RewardsIncome)
	}
}

func TestPlanPage(t *testing.T) {
	s, h := setup(t)
	csv := "date,asset,side,quantity,total_eur\n2026-01-05,KEEP,buy,4,400.00\n2026-02-05,GAIN,buy,1,100.00\n2026-06-05,GAIN,sell,1,350.00\n"
	if _, err := s.a.Import("t.csv", []byte(csv), ""); err != nil {
		t.Fatal(err)
	}
	body := do(h, authed(s, httptest.NewRequest("GET", "/classic/plan?year=2026", nil))).Body.String()
	for _, want := range []string{"EUR 1020.00</strong> of further gains would be tax-free", "When tax on a sale is due", "KEEP", "€100.00", "€355.00"} {
		if !strings.Contains(body, want) {
			t.Errorf("plan page lacks %q", want)
		}
	}
}

func TestSummaryPage(t *testing.T) {
	s, h := setup(t)
	if _, err := s.a.Import("c.csv", []byte("date,description,amount,currency\n2026-03-31,Interest payment,12.50,EUR\n2025-03-31,Interest payment,10.00,EUR\n"), ""); err != nil {
		t.Fatal(err)
	}
	body := do(h, authed(s, httptest.NewRequest("GET", "/classic/summary", nil))).Body.String()
	for _, want := range []string{"Year by year", "EUR 12.50", "EUR 10.00", "2026 by institution", "About fees"} {
		if !strings.Contains(body, want) {
			t.Errorf("summary page lacks %q", want)
		}
	}
}

// The Svelte app is served at / and at its own routes; the JSON API backs it.
func TestAppAndAPI(t *testing.T) {
	s, h := setup(t)
	if _, err := s.a.Import("c.csv", []byte("date,description,amount,currency\n2026-03-31,Interest payment,12.50,EUR\n"), ""); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/", "/plan", "/summary?year=2026"} {
		w := do(h, authed(s, httptest.NewRequest("GET", path, nil)))
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `<div id="app">`) || !strings.Contains(w.Header().Get("Content-Security-Policy"), "default-src 'self'") {
			t.Errorf("%s: %d %s", path, w.Code, w.Body.String())
		}
	}
	// Without the session cookie the app is refused, like every page.
	if w := do(h, httptest.NewRequest("GET", "/plan", nil)); w.Code != http.StatusUnauthorized {
		t.Fatalf("no token: %d", w.Code)
	}
	if w := do(h, authed(s, httptest.NewRequest("GET", "/classic", nil))); w.Code != http.StatusMovedPermanently || w.Header().Get("Location") != "/classic/" {
		t.Fatalf("/classic: %d %s", w.Code, w.Header().Get("Location"))
	}
	var meta Meta
	getJSON := func(path string, v any) int {
		w := do(h, authed(s, httptest.NewRequest("GET", path, nil)))
		if v != nil {
			if err := json.Unmarshal(w.Body.Bytes(), v); err != nil {
				t.Fatalf("%s: %v\n%s", path, err, w.Body.String())
			}
		}
		return w.Code
	}
	if getJSON("/api/meta", &meta); len(meta.Years) == 0 || meta.Notice == "" {
		t.Fatalf("meta = %+v", meta)
	}
	var plan struct {
		Year    int                   `json:"year"`
		TaxFree struct{ Minor int64 } `json:"tax_free"`
	}
	if code := getJSON("/api/plan?year=2026", &plan); code != 200 || plan.Year != 2026 || plan.TaxFree.Minor != 127000 {
		t.Fatalf("plan: %d %+v", code, plan)
	}
	var sum struct {
		Years []struct{ Year int } `json:"years"`
	}
	if code := getJSON("/api/summary", &sum); code != 200 || len(sum.Years) != 1 {
		t.Fatalf("summary: %d %+v", code, sum)
	}
	var e struct {
		Error string `json:"error"`
	}
	if code := getJSON("/api/explain?year=2026&id=no.such.figure", &e); code != http.StatusBadRequest || e.Error == "" {
		t.Fatalf("explain error: %d %+v", code, e)
	}
	if code := getJSON("/api/nothing", nil); code != http.StatusNotFound {
		t.Fatalf("unknown API path: %d", code)
	}
}
