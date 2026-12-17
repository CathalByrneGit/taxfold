package web

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/pdf/pdftest"
)

// postJSON sends a JSON body with the session cookie.
func postJSON(t *testing.T, s *Server, h http.Handler, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	b, _ := json.Marshal(body)
	req := authed(s, httptest.NewRequest("POST", path, bytes.NewReader(b)))
	req.Header.Set("Content-Type", "application/json")
	return do(h, req)
}

func decode(t *testing.T, w *httptest.ResponseRecorder, v any) {
	t.Helper()
	if err := json.Unmarshal(w.Body.Bytes(), v); err != nil {
		t.Fatalf("decode %d: %v\n%s", w.Code, err, w.Body.String())
	}
}

func getAPI(t *testing.T, s *Server, h http.Handler, path string, v any) int {
	t.Helper()
	w := do(h, authed(s, httptest.NewRequest("GET", path, nil)))
	if v != nil {
		decode(t, w, v)
	}
	return w.Code
}

// Writes take JSON only, so a cross-site HTML form cannot reach them; and
// a cross-origin request is refused before that.
func TestAPIWritesNeedJSON(t *testing.T) {
	s, h := setup(t)
	req := authed(s, httptest.NewRequest("POST", "/api/records/kind", strings.NewReader("id=a&kind=fee")))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if w := do(h, req); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "send JSON") {
		t.Fatalf("form post: %d %s", w.Code, w.Body.String())
	}
	req = authed(s, httptest.NewRequest("POST", "/api/records/kind", strings.NewReader(`{}`)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://evil.example")
	if w := do(h, req); w.Code != http.StatusForbidden {
		t.Fatalf("cross-origin: %d", w.Code)
	}
}

func TestAPIMetaListsYearsWithoutRules(t *testing.T) {
	s, h := setup(t)
	old := strings.ReplaceAll(string(mustRead(t, "aib_2026.csv")), "2026", "2021")
	if _, err := s.a.Import("aib_2021.csv", []byte(old), ""); err != nil {
		t.Fatal(err)
	}
	var m Meta
	getAPI(t, s, h, "/api/meta", &m)
	if !slices.Equal(m.DataYears, []int{2021}) || slices.Contains(m.RuleYears, 2021) || len(m.RuleYears) == 0 {
		t.Fatalf("meta = %+v", m)
	}
}

func TestAPIWithholdingFrom(t *testing.T) {
	s, h := setup(t)
	body := map[string]any{"institution": "Broker", "year": 2025, "value": "US"}
	if w := postJSON(t, s, h, "/api/settings/withholding-from", body); w.Code != http.StatusOK {
		t.Fatalf("add: %d %s", w.Code, w.Body.String())
	}
	if got := s.a.S.Settings().WithholdingFor("Broker", 2026); got != "US" {
		t.Fatalf("2026 = %q", got)
	}
	body["value"] = ""
	if w := postJSON(t, s, h, "/api/settings/withholding-from", body); w.Code != http.StatusOK {
		t.Fatalf("remove: %d %s", w.Code, w.Body.String())
	}
	if got := s.a.S.Settings().WithholdingFor("Broker", 2026); got != "" {
		t.Fatalf("after removing: %q", got)
	}
}

func TestAPITradeEdit(t *testing.T) {
	s, h := setup(t)
	if _, err := s.a.Import("trades.csv", mustRead(t, "trades_2026.csv"), ""); err != nil {
		t.Fatal(err)
	}
	id := s.a.S.Trades()[0].ID
	if w := postJSON(t, s, h, "/api/trades/edit", map[string]string{"trade_id": id, "side": "exclude"}); w.Code != http.StatusOK {
		t.Fatalf("edit: %d %s", w.Code, w.Body.String())
	}
	var rv struct {
		Edits map[string]struct {
			Side string `json:"side"`
		} `json:"edits"`
	}
	getAPI(t, s, h, "/api/records?year=all", &rv)
	if rv.Edits[id].Side != "exclude" {
		t.Fatalf("edits = %+v", rv.Edits)
	}
	if w := postJSON(t, s, h, "/api/trades/edit", map[string]string{"trade_id": "nope"}); w.Code != http.StatusBadRequest {
		t.Fatalf("unknown trade: %d", w.Code)
	}
}

func TestAPIWhatIfMany(t *testing.T) {
	s, h := setup(t)
	if w := postJSON(t, s, h, "/api/whatif/many", map[string]any{"sales": []any{}}); w.Code != http.StatusBadRequest {
		t.Fatalf("no sales: %d", w.Code)
	}
}

func TestAPIFindingDoneUnknown(t *testing.T) {
	s, h := setup(t)
	body := map[string]any{"year": 2026, "ids": []string{"no.such"}, "done": true}
	if w := postJSON(t, s, h, "/api/checks/done", body); w.Code == http.StatusOK {
		t.Fatalf("marked a finding that does not exist: %s", w.Body.String())
	}
}

func TestAPIWarningDone(t *testing.T) {
	s, h := setup(t)
	if _, err := s.a.Import("aib.csv", mustRead(t, "aib_2026.csv"), ""); err != nil {
		t.Fatal(err)
	}
	body := map[string]any{"year": 2026, "id": "dividends.check-origin", "done": true}
	if w := postJSON(t, s, h, "/api/warnings/done", body); w.Code != http.StatusOK {
		t.Fatalf("done: %d %s", w.Code, w.Body.String())
	}
	var done []string
	getAPI(t, s, h, "/api/warnings/done?year=2026", &done)
	if !slices.Equal(done, []string{"dividends.check-origin"}) {
		t.Fatalf("done = %v", done)
	}
}

func TestAPIHideWarning(t *testing.T) {
	s, h := setup(t)
	if w := postJSON(t, s, h, "/api/warnings", map[string]any{"id": "cgt.4week-crypto.a", "hidden": true}); w.Code != http.StatusOK {
		t.Fatalf("hide: %d %s", w.Code, w.Body.String())
	}
	var hidden []string
	getAPI(t, s, h, "/api/warnings", &hidden)
	if !slices.Equal(hidden, []string{"cgt.4week-crypto.a"}) {
		t.Fatalf("hidden = %v", hidden)
	}
}

func TestAPILivePricesOffByDefault(t *testing.T) {
	s, h := setup(t)
	var lp struct {
		Enabled bool `json:"enabled"`
	}
	getAPI(t, s, h, "/api/prices", &lp)
	if lp.Enabled {
		t.Fatal("live prices must be off by default")
	}
	if w := postJSON(t, s, h, "/api/prices/update", map[string]string{}); w.Code != http.StatusBadRequest {
		t.Fatalf("update while off: %d", w.Code)
	}
	if w := postJSON(t, s, h, "/api/prices", map[string]bool{"enabled": true}); w.Code != http.StatusOK {
		t.Fatalf("enable: %d %s", w.Code, w.Body.String())
	}
	getAPI(t, s, h, "/api/prices", &lp)
	if !lp.Enabled {
		t.Fatal("live prices did not turn on")
	}
}

func TestAPIRecordsAndReview(t *testing.T) {
	s, h := setup(t)
	if _, err := s.a.Import("aib.csv", mustRead(t, "aib_2026.csv"), ""); err != nil {
		t.Fatal(err)
	}
	var rv struct {
		Records []model.Record    `json:"records"`
		Kinds   []string          `json:"kinds"`
		Queued  map[string]string `json:"queued"`
	}
	getAPI(t, s, h, "/api/records?year=2026&kind=dividend_foreign", &rv)
	if len(rv.Records) != 1 || len(rv.Kinds) == 0 || rv.Queued == nil {
		t.Fatalf("records = %+v", rv)
	}
	id := rv.Records[0].ID
	// year=all spans years; a year with nothing imported is empty.
	all := rv
	getAPI(t, s, h, "/api/records?year=all", &all)
	if len(all.Records) == 0 || len(all.Records) != len(s.a.S.Records()) {
		t.Fatalf("all years: got %d records, want %d", len(all.Records), len(s.a.S.Records()))
	}
	none := rv
	getAPI(t, s, h, "/api/records?year=1999", &none)
	if len(none.Records) != 0 {
		t.Fatalf("1999: got %d records, want 0", len(none.Records))
	}
	if w := postJSON(t, s, h, "/api/records/kind", map[string]string{"id": id, "kind": "no_such_kind"}); w.Code != http.StatusBadRequest {
		t.Fatalf("bad kind: %d", w.Code)
	}
	if w := postJSON(t, s, h, "/api/records/kind", map[string]string{"id": id, "kind": "dividend_irish"}); w.Code != http.StatusOK {
		t.Fatalf("queue: %d %s", w.Code, w.Body.String())
	}
	var review struct {
		Rows []struct {
			Edit struct {
				To string `json:"to"`
			} `json:"edit"`
		} `json:"rows"`
		Unknown int `json:"unknown"`
	}
	getAPI(t, s, h, "/api/review?year=2026", &review)
	if len(review.Rows) != 1 || review.Rows[0].Edit.To != "dividend_irish" {
		t.Fatalf("review = %+v", review)
	}
	// Dropping one queued change leaves the record as it was.
	if w := postJSON(t, s, h, "/api/review/drop", map[string]string{"id": id}); w.Code != http.StatusOK {
		t.Fatalf("drop: %d %s", w.Code, w.Body.String())
	}
	if w := postJSON(t, s, h, "/api/review/drop", map[string]string{"id": id}); w.Code != http.StatusBadRequest {
		t.Fatalf("drop twice: %d, want 400", w.Code)
	}
	if q := s.a.S.Queue(); len(q) != 0 {
		t.Fatalf("queue after drop = %+v", q)
	}
	if w := postJSON(t, s, h, "/api/records/kind", map[string]string{"id": id, "kind": "dividend_irish"}); w.Code != http.StatusOK {
		t.Fatalf("requeue: %d", w.Code)
	}
	// Model off: suggesting reports why, without sending.
	var sug struct {
		Error string `json:"error"`
	}
	decode(t, postJSON(t, s, h, "/api/review/suggest", map[string]any{"year": 2026, "send": true}), &sug)
	if sug.Error == "" {
		t.Fatal("suggest with the model off must say why nothing was sent")
	}
	var applied struct {
		Applied int `json:"applied"`
	}
	decode(t, postJSON(t, s, h, "/api/review/apply", map[string]any{}), &applied)
	if applied.Applied != 1 {
		t.Fatalf("applied = %+v", applied)
	}
	if r, _ := s.a.S.Record(id); r.Kind != model.KindDividendIrish {
		t.Fatalf("kind after apply = %s", r.Kind)
	}
}

func TestAPIImportFormatsAndSettings(t *testing.T) {
	s, h := setup(t)
	sample := mustRead(t, filepath.Join("mappings", "examplebank_2026.csv"))
	spec := string(mustRead(t, filepath.Join("mappings", "examplebank.json")))

	var imp struct {
		Results []struct {
			File    string `json:"file"`
			OK      bool   `json:"ok"`
			Message string `json:"message"`
		} `json:"results"`
	}
	decode(t, do(h, multipartPost(t, s, "/api/import", nil, map[string][]byte{"files:examplebank_2026.csv": sample})), &imp)
	if len(imp.Results) != 1 || imp.Results[0].OK || !strings.Contains(imp.Results[0].Message, "no format matches") {
		t.Fatalf("import before a mapping = %+v", imp)
	}

	var fr struct {
		Saved bool   `json:"saved"`
		Error string `json:"error"`
		Test  *struct {
			OK bool `json:"ok"`
		} `json:"test"`
	}
	decode(t, do(h, multipartPost(t, s, "/api/formats", map[string]string{"spec": spec, "action": "test"}, map[string][]byte{"sample:examplebank_2026.csv": sample})), &fr)
	if fr.Test == nil || !fr.Test.OK || fr.Saved {
		t.Fatalf("test = %+v", fr)
	}
	decode(t, do(h, multipartPost(t, s, "/api/formats", map[string]string{"spec": spec, "action": "save"}, map[string][]byte{"sample:examplebank_2026.csv": sample})), &fr)
	if !fr.Saved {
		t.Fatalf("save = %+v", fr)
	}
	decode(t, do(h, multipartPost(t, s, "/api/import", nil, map[string][]byte{"files:examplebank_2026.csv": sample})), &imp)
	if !imp.Results[0].OK {
		t.Fatalf("import after the mapping = %+v", imp)
	}
	var info struct {
		Files []struct {
			Name string `json:"name"`
		} `json:"files"`
		Profiles []struct {
			Name string `json:"name"`
		} `json:"profiles"`
	}
	getAPI(t, s, h, "/api/import", &info)
	if len(info.Files) != 1 || len(info.Profiles) == 0 {
		t.Fatalf("import info = %+v", info)
	}
	var fm struct {
		Mappings []struct {
			Name string `json:"name"`
		} `json:"mappings"`
	}
	getAPI(t, s, h, "/api/formats", &fm)
	if len(fm.Mappings) != 1 {
		t.Fatalf("formats = %+v", fm)
	}
	if w := postJSON(t, s, h, "/api/formats/remove", map[string]string{"name": fm.Mappings[0].Name}); w.Code != http.StatusOK {
		t.Fatalf("remove: %d %s", w.Code, w.Body.String())
	}

	// Settings: saved together, or not at all.
	if w := postJSON(t, s, h, "/api/settings", map[string]any{"paye": true, "marginal": "33"}); w.Code != http.StatusBadRequest {
		t.Fatalf("bad marginal: %d", w.Code)
	}
	w := postJSON(t, s, h, "/api/settings", map[string]any{"paye": true, "marginal": "40", "paye_income": "55,000", "rewards_income": "yes", "exit_rate": "35",
		"dirt": map[string]string{"Example Bank": "no"}})
	if w.Code != http.StatusOK {
		t.Fatalf("settings: %d %s", w.Code, w.Body.String())
	}
	set := s.a.S.Settings()
	if set.MarginalRateBps != 4000 || set.PAYEIncomeCents != 5500000 || set.RewardsIncome != model.Yes || set.ExitTaxRateBps != 3500 || set.DIRTAtSource["Example Bank"] != model.No {
		t.Fatalf("settings saved = %+v", set)
	}
	var sv struct {
		PAYEIncome string `json:"paye_income"`
		ExitRate   string `json:"exit_rate"`
	}
	getAPI(t, s, h, "/api/settings", &sv)
	if sv.PAYEIncome != "55000.00" || sv.ExitRate != "35" {
		t.Fatalf("settings view = %+v", sv)
	}
	var ms struct {
		Enabled bool `json:"enabled"`
	}
	decode(t, postJSON(t, s, h, "/api/settings/model", map[string]any{"enabled": true, "provider": "openai", "name": "fake"}), &ms)
	if !ms.Enabled {
		t.Fatalf("model = %+v", ms)
	}
	// A rates file uploaded: used, nothing fetched.
	var fx struct {
		Loaded bool   `json:"loaded"`
		First  string `json:"first"`
	}
	decode(t, do(h, multipartPost(t, s, "/api/settings/fx", nil, map[string][]byte{"rates:rates.csv": []byte("Date,USD,\n2026-01-07,1.2000,\n")})), &fx)
	if !fx.Loaded || fx.First != "2026-01-07" {
		t.Fatalf("fx = %+v", fx)
	}
}

func TestAPIValuesDeadlinesChecks(t *testing.T) {
	s, h := setup(t)
	if _, err := s.a.Import("funds.csv", mustRead(t, "funds_2026.csv"), ""); err != nil {
		t.Fatal(err)
	}
	if w := postJSON(t, s, h, "/api/values/price", map[string]string{"asset": "dot", "eur": "5.53", "from": "2026-01-01", "to": "2026-01-31"}); w.Code != http.StatusOK {
		t.Fatalf("price: %d %s", w.Code, w.Body.String())
	}
	if w := postJSON(t, s, h, "/api/values/reorg", map[string]string{"date": "2026-11-17", "from": "OLDCO", "to": "NEWCO", "qty": "0.5"}); w.Code != http.StatusBadRequest {
		t.Fatalf("reorg without a value: %d", w.Code)
	}
	if w := postJSON(t, s, h, "/api/values/savings", map[string]string{"institution": "Raisin (Example Bank AG)", "opened": "2025-07-01", "amount": "10000", "rate": "3", "matures": "2026-07-01"}); w.Code != http.StatusOK {
		t.Fatalf("savings: %d %s", w.Code, w.Body.String())
	}
	if w := postJSON(t, s, h, "/api/values/savings", map[string]string{"institution": "Raisin", "opened": "2025-07-01", "amount": "10000", "rate": "3"}); w.Code != http.StatusBadRequest {
		t.Fatalf("savings without maturity: %d", w.Code)
	}
	if w := postJSON(t, s, h, "/api/values/rates", map[string]any{"year": 2026, "usc_exempt": "13000", "usc_bands": "12012:0.5,:8", "prsi": "4", "source": "https://www.revenue.ie/"}); w.Code != http.StatusBadRequest {
		t.Fatalf("rates for a year taxfold has: %d", w.Code)
	}
	if w := postJSON(t, s, h, "/api/values/remove", map[string]string{"id": "v1"}); w.Code != http.StatusOK {
		t.Fatalf("remove: %d", w.Code)
	}
	var vals struct {
		Values []struct {
			ID        string `json:"id"`
			RemovedAt string `json:"removed_at"`
		} `json:"values"`
	}
	getAPI(t, s, h, "/api/values", &vals)
	if len(vals.Values) != 2 || vals.Values[0].RemovedAt == "" || vals.Values[1].RemovedAt != "" {
		t.Fatalf("values = %+v", vals)
	}
	var cal struct {
		Deadlines []struct {
			Kind string `json:"kind"`
		} `json:"deadlines"`
	}
	getAPI(t, s, h, "/api/deadlines", &cal)
	found := false
	for _, d := range cal.Deadlines {
		found = found || d.Kind == "deemed_disposal"
	}
	if !found {
		t.Fatalf("deadlines = %+v", cal)
	}
	w := do(h, authed(s, httptest.NewRequest("GET", "/api/deadlines.ics", nil)))
	if w.Code != http.StatusOK || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/calendar") {
		t.Fatalf("ics: %d %s", w.Code, w.Header().Get("Content-Type"))
	}
	w = do(h, authed(s, httptest.NewRequest("GET", "/api/evidence.zip?year=2026", nil)))
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "application/zip" ||
		!strings.Contains(w.Header().Get("Content-Disposition"), "taxfold-evidence-2026.zip") {
		t.Fatalf("evidence: %d %s %s", w.Code, w.Header().Get("Content-Type"), w.Body.String())
	}
	if zr, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len())); err != nil || len(zr.File) < 5 {
		t.Fatalf("evidence zip: %v", err)
	}
	if w := do(h, httptest.NewRequest("GET", "/api/evidence.zip", nil)); w.Code == http.StatusOK {
		t.Fatal("the evidence pack must need the session token")
	}
	if w := postJSON(t, s, h, "/api/backup", map[string]string{"passphrase": "short"}); w.Code != http.StatusBadRequest {
		t.Fatalf("short passphrase: %d", w.Code)
	}
	if w := postJSON(t, s, h, "/api/backup", map[string]string{"passphrase": "a long example phrase"}); w.Code != http.StatusOK ||
		!strings.HasPrefix(w.Body.String(), "TAXFOLD-BACKUP-1") {
		t.Fatalf("backup: %d %.40q", w.Code, w.Body.String())
	}
	var checks struct {
		Year     int `json:"year"`
		Accounts []struct {
			Name string `json:"name"`
		} `json:"accounts"`
	}
	if code := getAPI(t, s, h, "/api/checks?year=2026", &checks); code != http.StatusOK || checks.Year != 2026 || checks.Accounts == nil {
		t.Fatalf("checks: %d %+v", code, checks)
	}
	var docs struct {
		Items []struct {
			Institution, Document, Status string
		} `json:"items"`
	}
	if code := getAPI(t, s, h, "/api/documents?year=2026", &docs); code != http.StatusOK || len(docs.Items) == 0 {
		t.Fatalf("documents: %d %+v", code, docs)
	}
	// A scan with the model off: the preview says why it cannot be sent.
	var scan struct {
		Error string `json:"error"`
	}
	w = do(h, multipartPost(t, s, "/api/import/scan", map[string]string{"action": "preview"}, map[string][]byte{"pdf:scan.pdf": []byte("not a pdf")}))
	decode(t, w, &scan)
	if scan.Error == "" {
		t.Fatalf("scan of a non-PDF: %s", w.Body.String())
	}
	if w := postJSON(t, s, h, "/api/import/scan/rows", map[string]string{"name": "x.csv", "csv": ""}); w.Code != http.StatusBadRequest {
		t.Fatalf("empty scan rows: %d", w.Code)
	}
}

// fakeModel answers every chat request with content and counts requests.
func fakeModel(t *testing.T, content string, check func(body string)) (*httptest.Server, *int) {
	t.Helper()
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n++
		b, _ := io.ReadAll(r.Body)
		if check != nil {
			check(string(b))
		}
		out, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": content}}}})
		w.Write(out)
	}))
	t.Cleanup(srv.Close)
	return srv, &n
}

// A model only proposes: a suggested mapping is tested and logged, never
// saved; nothing is sent until the person asks; identifiers are redacted.
func TestAPIModelSuggestsMapping(t *testing.T) {
	s, h := setup(t)
	sample := mustRead(t, filepath.Join("mappings", "examplebank_2026.csv"))
	spec := mustRead(t, filepath.Join("mappings", "examplebank.json"))
	var fr struct {
		Spec       string `json:"spec"`
		Suggestion *struct {
			Blocked string `json:"blocked"`
			Sent    bool   `json:"sent"`
			Prompt  *struct {
				User string `json:"user"`
			} `json:"prompt"`
		} `json:"suggestion"`
		Test *struct {
			OK bool `json:"ok"`
		} `json:"test"`
	}
	decode(t, do(h, multipartPost(t, s, "/api/formats", map[string]string{"action": "preview"}, map[string][]byte{"sample:examplebank_2026.csv": sample})), &fr)
	if fr.Suggestion == nil || fr.Suggestion.Blocked == "" || !strings.Contains(fr.Suggestion.Prompt.User, "EXAMPLE EMPLOYER LTD") || strings.Contains(fr.Suggestion.Prompt.User, "IE00EXMP") {
		t.Fatalf("preview while off = %+v", fr.Suggestion)
	}
	fake, requests := fakeModel(t, string(spec), func(body string) {
		if strings.Contains(body, "IE00EXMP") {
			t.Error("unredacted account number sent")
		}
	})
	if w := postJSON(t, s, h, "/api/settings/model", map[string]any{"enabled": true, "provider": "openai", "name": "fake", "endpoint": fake.URL}); w.Code != http.StatusOK {
		t.Fatalf("model settings: %d %s", w.Code, w.Body.String())
	}
	fr.Suggestion = nil
	decode(t, do(h, multipartPost(t, s, "/api/formats", map[string]string{"action": "preview"}, map[string][]byte{"sample:examplebank_2026.csv": sample})), &fr)
	if fr.Suggestion == nil || fr.Suggestion.Blocked != "" || fr.Suggestion.Sent || *requests != 0 {
		t.Fatalf("preview = %+v, requests %d", fr.Suggestion, *requests)
	}
	decode(t, do(h, multipartPost(t, s, "/api/formats", map[string]string{"action": "suggest"}, map[string][]byte{"sample:examplebank_2026.csv": sample})), &fr)
	if *requests != 1 || !fr.Suggestion.Sent || fr.Test == nil || !fr.Test.OK || !strings.Contains(fr.Spec, `"examplebank"`) {
		t.Fatalf("suggest = %+v test %+v, requests %d", fr.Suggestion, fr.Test, *requests)
	}
	if len(s.a.S.ModelCalls()) != 1 || len(s.a.Mappings()) != 0 {
		t.Fatal("a suggestion is logged and never saved")
	}
}

func TestAPIModelSuggestsKinds(t *testing.T) {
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
	fake, requests := fakeModel(t, string(reply), nil)
	if err := s.a.SetModel(model.ModelSettings{Enabled: true, Provider: "openai", Name: "fake", Endpoint: fake.URL}); err != nil {
		t.Fatal(err)
	}
	var run struct {
		Result struct {
			Sent   bool `json:"sent"`
			Prompt *struct {
				Rows int `json:"rows"`
			} `json:"prompt"`
			Queued []struct {
				Reason string `json:"reason"`
			} `json:"queued"`
		} `json:"result"`
		Error string `json:"error"`
	}
	decode(t, postJSON(t, s, h, "/api/review/suggest", map[string]any{"year": 2026}), &run)
	if run.Result.Sent || run.Result.Prompt == nil || run.Result.Prompt.Rows == 0 || *requests != 0 {
		t.Fatalf("preview = %+v, requests %d", run, *requests)
	}
	decode(t, postJSON(t, s, h, "/api/review/suggest", map[string]any{"year": 2026, "send": true}), &run)
	if *requests != 1 || len(run.Result.Queued) != 1 || run.Result.Queued[0].Reason != "moved to savings" {
		t.Fatalf("send = %+v, requests %d", run, *requests)
	}
	q := s.a.S.Queue()
	if len(q) != 1 || q[0].By != "llm:fake" {
		t.Fatalf("queue = %+v", q)
	}
	if r, _ := s.a.S.Record(target); r.Kind != "unknown" {
		t.Fatal("suggestion applied without the person")
	}
}

// A scanned PDF goes only to a model on this computer; the rows come back as
// CSV for the person to import, checked against the statement's balances.
func TestAPIScannedPDF(t *testing.T) {
	s, h := setup(t)
	scan := pdftest.Build([]pdftest.Page{{Image: pdftest.Sample(40, 50, 10), Encoding: pdftest.JPEG}}, pdftest.Options{})
	reply := `{"institution":"Example Bank","currency":"EUR","opening_balance":"10.00","closing_balance":"7.50",
		"rows":[{"page":1,"date":"2026-04-02","description":"EXAMPLE CAFE","amount":"-2.50"}]}`
	fake, requests := fakeModel(t, reply, nil)
	if err := s.a.SetModel(model.ModelSettings{Enabled: true, Provider: "openai", Name: "fake-vision", Endpoint: fake.URL}); err != nil {
		t.Fatal(err)
	}
	type extraction struct {
		Sent    bool   `json:"sent"`
		OK      bool   `json:"ok"`
		CSV     string `json:"csv"`
		CSVName string `json:"csv_name"`
		Pages   int    `json:"pages"`
	}
	var res struct {
		Result extraction `json:"result"`
		Error  string     `json:"error"`
	}
	decode(t, do(h, multipartPost(t, s, "/api/import/scan", map[string]string{"action": "preview"}, map[string][]byte{"pdf:march.pdf": scan})), &res)
	if res.Result.Sent || res.Result.Pages != 1 || *requests != 0 {
		t.Fatalf("preview = %+v, requests %d", res, *requests)
	}
	decode(t, do(h, multipartPost(t, s, "/api/import/scan", map[string]string{"action": "send"}, map[string][]byte{"pdf:march.pdf": scan})), &res)
	if *requests != 1 || !res.Result.OK || !strings.Contains(res.Result.CSV, "EXAMPLE CAFE,-2.50,EUR") || len(s.a.S.Files()) != 0 {
		t.Fatalf("send = %+v, requests %d", res, *requests)
	}
	var imp struct {
		OK bool `json:"ok"`
	}
	decode(t, postJSON(t, s, h, "/api/import/scan/rows", map[string]string{"name": res.Result.CSVName, "csv": res.Result.CSV}), &imp)
	recs := s.a.S.Records()
	if !imp.OK || len(recs) != 1 || recs[0].Profile != "extracted" || recs[0].Institution != "Example Bank" {
		t.Fatalf("import rows: %+v, records %+v", imp, recs)
	}
}

func TestAPIWhatIf(t *testing.T) {
	s, h := setup(t)
	if _, err := s.a.Import("trades.csv", []byte("date,asset,side,quantity,total_eur\n2025-01-10,GAIN,buy,10,1000.00\n"), ""); err != nil {
		t.Fatal(err)
	}
	var res struct {
		Gain struct {
			Minor int64 `json:"minor"`
		} `json:"gain"`
		Lots  []any    `json:"lots"`
		Notes []string `json:"notes"`
	}
	w := postJSON(t, s, h, "/api/whatif", map[string]string{"asset": "GAIN", "price": "300", "date": "2026-06-01"})
	decode(t, w, &res)
	if w.Code != http.StatusOK || res.Gain.Minor != 200000 || len(res.Lots) != 1 || len(res.Notes) == 0 {
		t.Fatalf("whatif: %d %s", w.Code, w.Body.String())
	}
	if w := postJSON(t, s, h, "/api/whatif", map[string]string{"asset": "GAIN", "qty": "11", "price": "1"}); w.Code != http.StatusBadRequest {
		t.Fatalf("selling more than held: %d, want 400", w.Code)
	}
	if n := len(s.a.S.Trades()); n != 1 {
		t.Fatalf("whatif stored a trade: %d trades", n)
	}
}

func TestAPISheet(t *testing.T) {
	s, h := setup(t)
	if _, err := s.a.Import("trades.csv", []byte("date,asset,side,quantity,total_eur\n2025-01-10,GAIN,buy,10,1000.00\n2026-05-01,GAIN,sell,10,3000.00\n"), ""); err != nil {
		t.Fatal(err)
	}
	var sh struct {
		Forms []string `json:"forms"`
		Lines []struct {
			Form, Line, Status string
			Options            []string `json:"options"`
		} `json:"lines"`
	}
	if code := getAPI(t, s, h, "/api/sheet?year=2026", &sh); code != http.StatusOK || len(sh.Forms) == 0 || len(sh.Lines) == 0 {
		t.Fatalf("sheet: %d %+v", code, sh)
	}
	for _, l := range sh.Lines {
		if l.Options == nil {
			t.Fatalf("options must be [] not null: %+v", l)
		}
	}
}

func TestAPIReliefs(t *testing.T) {
	s, h := setup(t)
	claim := `{"year":2026,"kind":"health","description":"GP visits","amount":"1500","refund":"200"}`
	var v struct {
		ID     string `json:"id"`
		Relief struct {
			Receipts []struct{ Name, SHA256 string }
		} `json:"relief"`
	}
	decode(t, do(h, multipartPost(t, s, "/api/reliefs", map[string]string{"claim": claim},
		map[string][]byte{"receipts:gp.txt": []byte("synthetic receipt")})), &v)
	if v.ID == "" || len(v.Relief.Receipts) != 1 || v.Relief.Receipts[0].Name != "gp.txt" {
		t.Fatalf("add: %+v", v)
	}
	w := do(h, multipartPost(t, s, "/api/reliefs", map[string]string{"claim": `{"year":2026,"kind":"gym","amount":"10"}`}, nil))
	if w.Code == http.StatusOK || !strings.Contains(w.Body.String(), "error") {
		t.Fatalf("bad kind: %d %s", w.Code, w.Body)
	}
	var rv struct {
		Total  struct{ Minor int64 } `json:"total"`
		Lines  []struct{ Form12 string }
		Claims []json.RawMessage `json:"claims"`
		Flags  []json.RawMessage `json:"flags"`
	}
	if code := getAPI(t, s, h, "/api/reliefs?year=2026", &rv); code != http.StatusOK || len(rv.Claims) != 1 || len(rv.Lines) != 1 || rv.Flags == nil {
		t.Fatalf("reliefs: %d %+v", code, rv)
	}
	// Marginal rate unknown does not matter for health: 20% of €1,300.
	if rv.Total.Minor != 26000 || rv.Lines[0].Form12 != "Panel 78" {
		t.Fatalf("reliefs: %+v", rv)
	}
}

func TestAPIGlossary(t *testing.T) {
	s, h := setup(t)
	var g struct {
		Terms []struct {
			ID, Term, Text, Source string
			Match                  []string
		} `json:"terms"`
	}
	if code := getAPI(t, s, h, "/api/glossary", &g); code != http.StatusOK || len(g.Terms) < 20 {
		t.Fatalf("glossary: %d %d terms", code, len(g.Terms))
	}
	if code := getAPI(t, s, h, "/api/glossary?q=dirt", &g); code != http.StatusOK || len(g.Terms) != 1 || g.Terms[0].ID != "dirt" {
		t.Fatalf("q=dirt: %+v", g.Terms)
	}
	if code := getAPI(t, s, h, "/api/glossary?q=nothing-like-this", &g); code != http.StatusOK || g.Terms == nil || len(g.Terms) != 0 {
		t.Fatalf("no match must be []: %+v", g.Terms)
	}
}

func TestAPIAskNeedsConfirming(t *testing.T) {
	s, h := setup(t)
	hits := 0
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.Write([]byte(`{"choices":[{"message":{"content":"Because."}}]}`))
	}))
	defer fake.Close()
	if err := s.a.SetModel(model.ModelSettings{Enabled: true, Provider: "openai", Name: "fake", Endpoint: fake.URL}); err != nil {
		t.Fatal(err)
	}
	type askResult struct {
		NeedsConfirm bool   `json:"needs_confirm"`
		Conversation string `json:"conversation"`
		Answer       string `json:"answer"`
		Prompt       struct {
			SHA256 string `json:"sha256"`
		} `json:"prompt"`
	}
	var first askResult
	decode(t, postJSON(t, s, h, "/api/ask", map[string]any{"year": 2026, "question": "why?"}), &first)
	if !first.NeedsConfirm || hits != 0 {
		t.Fatalf("first = %+v, hits = %d", first, hits)
	}
	var sent askResult
	decode(t, postJSON(t, s, h, "/api/ask", map[string]any{"year": 2026, "question": "why?", "confirm": first.Prompt.SHA256}), &sent)
	if sent.Answer != "Because." || sent.Conversation == "" || hits != 1 {
		t.Fatalf("sent = %+v, hits = %d", sent, hits)
	}
}

func TestAPIQuery(t *testing.T) {
	s, h := setup(t)
	var res struct {
		Columns []string `json:"columns"`
		Rows    [][]any  `json:"rows"`
	}
	decode(t, postJSON(t, s, h, "/api/query", map[string]any{"sql": "SELECT 1 AS one"}), &res)
	if len(res.Columns) != 1 || res.Columns[0] != "one" || len(res.Rows) != 1 {
		t.Fatalf("got %+v", res)
	}
	if body := postJSON(t, s, h, "/api/query", map[string]any{"sql": "DELETE FROM payments"}).Body.String(); !strings.Contains(body, "only SELECT") {
		t.Fatalf("a write was not refused: %s", body)
	}
}

func TestAPIAskStreamShowsToolCalls(t *testing.T) {
	s, h := setup(t)
	calls := 0
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		sql := "SELECT nope"
		if calls > 1 {
			sql = "SELECT 1 AS n"
		}
		args, _ := json.Marshal(map[string]string{"title": "T", "sql": sql, "chart": "table"})
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{
			"tool_calls": []any{map[string]any{"function": map[string]any{"name": "show", "arguments": string(args)}}}}}}})
	}))
	defer fake.Close()
	if err := s.a.SetModel(model.ModelSettings{Enabled: true, Provider: "openai", Name: "fake", Endpoint: fake.URL}); err != nil {
		t.Fatal(err)
	}
	type line struct {
		Type   string `json:"type"`
		Error  string `json:"error"`
		Result struct {
			Prompt struct {
				SHA256 string `json:"sha256"`
			} `json:"prompt"`
		} `json:"result"`
	}
	read := func(body map[string]any) []line {
		t.Helper()
		dec := json.NewDecoder(postJSON(t, s, h, "/api/ask/stream", body).Body)
		var out []line
		for dec.More() {
			var l line
			if err := dec.Decode(&l); err != nil {
				t.Fatal(err)
			}
			out = append(out, l)
		}
		return out
	}
	first := read(map[string]any{"year": 2026, "question": "one?"})
	if len(first) != 1 || first[0].Type != "done" || calls != 0 {
		t.Fatalf("must ask for confirmation first: %+v", first)
	}
	got := read(map[string]any{"year": 2026, "question": "one?", "confirm": first[0].Result.Prompt.SHA256})
	var types []string
	for _, l := range got {
		types = append(types, l.Type)
	}
	if strings.Join(types, " ") != "tool_call tool_result tool_call tool_result done" {
		t.Fatalf("events = %v", types)
	}
	if got[1].Error == "" || got[3].Error != "" {
		t.Fatalf("the failed query and its retry should both show: %+v", got)
	}
}
