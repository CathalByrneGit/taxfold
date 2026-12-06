package mcp

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/app"
	"github.com/CathalByrneGit/taxfold/internal/juris/ie"
	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/report"
)

type rpcResp struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *rpcError       `json:"error"`
}

type callResult struct {
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
	StructuredContent json.RawMessage `json:"structuredContent"`
	IsError           bool            `json:"isError"`
}

func newApp(t *testing.T) *app.App {
	t.Helper()
	a, err := app.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	return a
}

// session sends raw lines through Serve and returns the response lines.
func session(t *testing.T, a *app.App, lines ...string) []rpcResp {
	t.Helper()
	var out bytes.Buffer
	if err := New(a, "test", nil).Serve(strings.NewReader(strings.Join(lines, "\n")+"\n"), &out); err != nil {
		t.Fatal(err)
	}
	var resps []rpcResp
	sc := bufio.NewScanner(&out)
	sc.Buffer(nil, 16<<20)
	for sc.Scan() {
		var r rpcResp
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			t.Fatalf("response is not JSON: %s", sc.Text())
		}
		if r.JSONRPC != "2.0" {
			t.Fatalf("response without jsonrpc 2.0: %s", sc.Text())
		}
		resps = append(resps, r)
	}
	return resps
}

func req(id int, method string, params any) string {
	b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	return string(b)
}

func call(id int, name string, args any) string {
	return req(id, "tools/call", map[string]any{"name": name, "arguments": args})
}

// callOK runs one tool call and decodes its structured result into v.
func callOK(t *testing.T, a *app.App, name string, args any, v any) callResult {
	t.Helper()
	rs := session(t, a, call(1, name, args))
	if len(rs) != 1 || rs[0].Error != nil {
		t.Fatalf("%s: %+v", name, rs)
	}
	var cr callResult
	if err := json.Unmarshal(rs[0].Result, &cr); err != nil {
		t.Fatal(err)
	}
	if cr.IsError {
		t.Fatalf("%s returned a tool error: %+v", name, cr.Content)
	}
	if len(cr.Content) != 1 || cr.Content[0].Type != "text" {
		t.Fatalf("%s: content = %+v", name, cr.Content)
	}
	// The text block carries the same JSON as structuredContent.
	var fromText, fromStruct any
	if err := json.Unmarshal([]byte(cr.Content[0].Text), &fromText); err != nil {
		t.Fatalf("%s: text is not JSON: %v", name, err)
	}
	json.Unmarshal(cr.StructuredContent, &fromStruct)
	if !reflect.DeepEqual(fromText, fromStruct) {
		t.Fatalf("%s: text and structuredContent differ", name)
	}
	if v != nil {
		if err := json.Unmarshal(cr.StructuredContent, v); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	return cr
}

func fixture(name string) string { return filepath.Join("..", "..", "testdata", name) }

func importAll(t *testing.T, a *app.App) {
	t.Helper()
	files, err := filepath.Glob(fixture("*.csv"))
	if err != nil || len(files) == 0 {
		t.Fatalf("fixtures: %v", err)
	}
	for _, f := range files {
		callOK(t, a, "import_file", map[string]any{"path": f}, nil)
	}
}

func TestInitialize(t *testing.T) {
	a := newApp(t)
	for _, tc := range []struct{ asked, want string }{
		{ProtocolVersion, ProtocolVersion},
		{"2024-11-05", "2024-11-05"},
		{"1999-01-01", ProtocolVersion},
		{"", ProtocolVersion},
	} {
		rs := session(t, a, req(1, "initialize", map[string]any{
			"protocolVersion": tc.asked, "capabilities": map[string]any{},
			"clientInfo": map[string]any{"name": "test", "version": "1"},
		}))
		var res struct {
			ProtocolVersion string `json:"protocolVersion"`
			Capabilities    struct {
				Tools *struct{} `json:"tools"`
			} `json:"capabilities"`
			ServerInfo struct {
				Name, Version string
			} `json:"serverInfo"`
			Instructions string `json:"instructions"`
		}
		if len(rs) != 1 || rs[0].Error != nil || json.Unmarshal(rs[0].Result, &res) != nil {
			t.Fatalf("initialize: %+v", rs)
		}
		if res.ProtocolVersion != tc.want {
			t.Errorf("asked %q, got %q, want %q", tc.asked, res.ProtocolVersion, tc.want)
		}
		if res.Capabilities.Tools == nil || res.ServerInfo.Name != "taxfold" || res.ServerInfo.Version != "test" {
			t.Errorf("result = %+v", res)
		}
		if !strings.Contains(res.Instructions, ie.Notice) {
			t.Error("instructions must carry the not-tax-advice notice")
		}
	}
}

func TestToolList(t *testing.T) {
	rs := session(t, newApp(t), req(1, "tools/list", nil))
	var res struct {
		Tools []struct {
			Name        string         `json:"name"`
			Description string         `json:"description"`
			InputSchema map[string]any `json:"inputSchema"`
			Annotations map[string]any `json:"annotations"`
		} `json:"tools"`
	}
	if len(rs) != 1 || json.Unmarshal(rs[0].Result, &res) != nil {
		t.Fatalf("tools/list: %+v", rs)
	}
	var names []string
	writers := map[string]bool{}
	for _, tl := range res.Tools {
		names = append(names, tl.Name)
		if tl.Description == "" {
			t.Errorf("%s has no description", tl.Name)
		}
		if tl.InputSchema["type"] != "object" || tl.InputSchema["additionalProperties"] != false {
			t.Errorf("%s: input schema must be a closed object: %v", tl.Name, tl.InputSchema)
		}
		if tl.Annotations["readOnlyHint"] != true {
			writers[tl.Name] = true
		}
		if tl.Annotations["destructiveHint"] != false {
			t.Errorf("%s must not be destructive", tl.Name)
		}
	}
	sort.Strings(names)
	want := []string{"explain_figure", "get_filing_sheet", "get_glossary", "get_plan", "get_reliefs", "get_report", "get_review_queue", "get_settings", "get_summary", "import_file",
		"list_deadlines", "list_files", "list_profiles", "list_records", "list_trades", "list_values", "list_years", "queue_kind_change", "run_checks", "test_mapping"}
	if !reflect.DeepEqual(names, want) {
		t.Fatalf("tools = %v\nwant    %v", names, want)
	}
	// Agents may only import and queue. Applying, discarding and settings stay with the person.
	if !reflect.DeepEqual(writers, map[string]bool{"import_file": true, "queue_kind_change": true}) {
		t.Fatalf("write tools = %v", writers)
	}
}

func TestReportMatchesCLI(t *testing.T) {
	a := newApp(t)
	importAll(t, a)
	var got any
	callOK(t, a, "get_report", map[string]any{"year": 2026}, &got)
	res, err := a.Report(2026)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := report.JSON(&buf, res); err != nil {
		t.Fatal(err)
	}
	var want any
	json.Unmarshal(buf.Bytes(), &want)
	if !reflect.DeepEqual(got, want) {
		t.Fatal("get_report differs from `taxfold report --json`")
	}
	// Default year is the latest with data.
	var def struct{ Year int }
	callOK(t, a, "get_report", map[string]any{}, &def)
	if def.Year != a.Years()[0] {
		t.Fatalf("default year = %d", def.Year)
	}
}

func TestImportIsIdempotent(t *testing.T) {
	a := newApp(t)
	var first, second map[string]any
	callOK(t, a, "import_file", map[string]any{"path": fixture("aib_2026.csv")}, &first)
	callOK(t, a, "import_file", map[string]any{"path": fixture("aib_2026.csv")}, &second)
	if first["duplicate"] != false || first["profile"] != "aib" || first["records"] != float64(4) {
		t.Fatalf("first import = %v", first)
	}
	if second["duplicate"] != true || second["sha256"] != first["sha256"] {
		t.Fatalf("second import = %v", second)
	}
	if n := len(a.S.Files()); n != 1 {
		t.Fatalf("files = %d", n)
	}
}

func TestRecordsPagingAndFilter(t *testing.T) {
	a := newApp(t)
	importAll(t, a)
	type page struct {
		Year    int            `json:"year"`
		Total   int            `json:"total"`
		Offset  int            `json:"offset"`
		Records []model.Record `json:"records"`
	}
	var all page
	callOK(t, a, "list_records", map[string]any{"year": 2026}, &all)
	if all.Total == 0 || len(all.Records) != all.Total {
		t.Fatalf("all = %d of %d", len(all.Records), all.Total)
	}
	var p2 page
	callOK(t, a, "list_records", map[string]any{"year": 2026, "offset": 2, "limit": 3}, &p2)
	if p2.Total != all.Total || len(p2.Records) != 3 || p2.Records[0].ID != all.Records[2].ID {
		t.Fatalf("page 2 = %+v", p2)
	}
	var past page
	callOK(t, a, "list_records", map[string]any{"year": 2026, "offset": 10000}, &past)
	if past.Records == nil || len(past.Records) != 0 {
		t.Fatal("past the end must be [], not null")
	}
	var divs page
	callOK(t, a, "list_records", map[string]any{"year": 2026, "kind": "dividend_foreign"}, &divs)
	if want := len(a.RecordsIn(2026, model.KindDividendForeign)); want == 0 || divs.Total != want || divs.Records[0].Kind != model.KindDividendForeign {
		t.Fatalf("dividends = %+v", divs)
	}
	var empty page
	callOK(t, a, "list_records", map[string]any{"year": 2019}, &empty)
	if empty.Records == nil {
		t.Fatal("empty year must be [], not null")
	}
}

func TestQueueIsNotApplied(t *testing.T) {
	a := newApp(t)
	importAll(t, a)
	div := a.RecordsIn(2026, model.KindDividendForeign)[0]
	var out map[string]any
	callOK(t, a, "queue_kind_change", map[string]any{"record_id": div.ID, "kind": "dividend_irish"}, &out)
	if out["pending"] != float64(1) {
		t.Fatalf("out = %v", out)
	}
	if r, _ := a.S.Record(div.ID); r.Kind != model.KindDividendForeign || r.Version != 1 {
		t.Fatal("queue_kind_change must not apply the change")
	}
	var q struct {
		Pending []queued     `json:"pending"`
		Applied []model.Kind `json:"applied"`
	}
	callOK(t, a, "get_review_queue", map[string]any{}, &q)
	if len(q.Pending) != 1 || q.Pending[0].RecordID != div.ID || q.Pending[0].To != model.KindDividendIrish || q.Pending[0].Date == "" {
		t.Fatalf("queue = %+v", q)
	}
	if q.Applied == nil {
		t.Fatal("applied must be [], not null")
	}
}

func TestExplain(t *testing.T) {
	a := newApp(t)
	importAll(t, a)
	var out struct {
		Explanation app.Explanation `json:"explanation"`
		Notice      string          `json:"notice"`
	}
	callOK(t, a, "explain_figure", map[string]any{"figure_id": "cgt.gains", "year": 2026}, &out)
	if out.Explanation.Figure.ID != "cgt.gains" || len(out.Explanation.Trades) == 0 || len(out.Explanation.Rules) == 0 || out.Notice != ie.Notice {
		t.Fatalf("explain = %+v", out)
	}
}

func TestOtherReadTools(t *testing.T) {
	a := newApp(t)
	importAll(t, a)
	for _, name := range []string{"list_years", "list_deadlines", "run_checks", "list_trades", "list_files", "list_profiles", "get_settings"} {
		var v map[string]any
		callOK(t, a, name, map[string]any{}, &v)
		if len(v) == 0 {
			t.Errorf("%s returned nothing", name)
		}
	}
}

func TestErrors(t *testing.T) {
	a := newApp(t)
	importAll(t, a)
	tooLong := `{"jsonrpc":"2.0","id":9,"method":"ping","params":{"x":"` + strings.Repeat("a", maxMessage) + `"}}`
	rs := session(t, a,
		`{not json`,
		`[{"jsonrpc":"2.0","id":1,"method":"ping"}]`,
		req(2, "no/such/method", nil),
		call(3, "no_such_tool", map[string]any{}),
		call(4, "list_records", map[string]any{"bogus": 1}),
		call(5, "list_records", map[string]any{"kind": "not_a_kind"}),
		call(6, "queue_kind_change", map[string]any{"record_id": "missing", "kind": "fee"}),
		call(7, "explain_figure", map[string]any{"figure_id": "no.such.figure"}),
		call(8, "import_file", map[string]any{"path": fixture("does_not_exist.csv")}),
		tooLong,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","method":"no/such/notification"}`,
		req(10, "ping", nil),
	)
	codes := []int{codeParse, codeInvalidRequest, codeMethodNotFound, codeInvalidParams, codeInvalidParams, codeInvalidParams}
	if len(rs) != 11 {
		t.Fatalf("got %d responses, want 11 (notifications get none): %+v", len(rs), rs)
	}
	for i, c := range codes {
		if rs[i].Error == nil || rs[i].Error.Code != c {
			t.Errorf("response %d: error = %+v, want code %d", i, rs[i].Error, c)
		}
	}
	// Failures inside a tool come back as isError results the model can read.
	for i := 6; i <= 8; i++ {
		var cr callResult
		if rs[i].Error != nil || json.Unmarshal(rs[i].Result, &cr) != nil || !cr.IsError || cr.Content[0].Text == "" {
			t.Errorf("response %d should be a tool error result: %s %+v", i, rs[i].Result, rs[i].Error)
		}
		if strings.Contains(cr.Content[0].Text, "/") && i == 8 {
			t.Errorf("error leaks a path: %s", cr.Content[0].Text)
		}
	}
	if rs[9].Error == nil || rs[9].Error.Code != codeInvalidRequest {
		t.Errorf("over-long message: %+v", rs[9])
	}
	if string(rs[10].ID) != "10" || string(rs[10].Result) != "{}" {
		t.Errorf("ping after errors = %s %s", rs[10].ID, rs[10].Result)
	}
	if len(a.S.Queue()) != 0 {
		t.Fatal("failed calls changed the queue")
	}
}

func TestImportRejectsDirectory(t *testing.T) {
	a := newApp(t)
	rs := session(t, a, call(1, "import_file", map[string]any{"path": t.TempDir()}))
	var cr callResult
	json.Unmarshal(rs[0].Result, &cr)
	if !cr.IsError || !strings.Contains(cr.Content[0].Text, "not a regular file") {
		t.Fatalf("got %+v", cr)
	}
}

func TestStringIDsEchoed(t *testing.T) {
	rs := session(t, newApp(t), `{"jsonrpc":"2.0","id":"abc-1","method":"ping"}`)
	if len(rs) != 1 || string(rs[0].ID) != `"abc-1"` {
		t.Fatalf("got %+v", rs)
	}
}

func ExampleServer_Serve() {
	dir, _ := os.MkdirTemp("", "taxfold-mcp")
	defer os.RemoveAll(dir)
	a, err := app.Open(dir)
	if err != nil {
		fmt.Println(err) // fails the example with the reason, not a nil panic
		return
	}
	defer a.Close()
	var out bytes.Buffer
	New(a, "dev", nil).Serve(strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`+"\n"), &out)
	fmt.Print(out.String())
	// Output: {"jsonrpc":"2.0","id":1,"result":{}}
}

func TestTestMapping(t *testing.T) {
	a := newApp(t)
	spec, err := os.ReadFile(fixture(filepath.Join("mappings", "examplebank.json")))
	if err != nil {
		t.Fatal(err)
	}
	sample := fixture(filepath.Join("mappings", "examplebank_2026.csv"))
	var res app.MappingTest
	callOK(t, a, "test_mapping", map[string]any{"path": sample, "mapping": json.RawMessage(spec)}, &res)
	if !res.OK || res.Records != 5 || res.File != "examplebank_2026.csv" {
		t.Fatalf("test_mapping = %+v", res)
	}
	if len(a.Mappings()) != 0 || len(a.S.Files()) != 0 {
		t.Fatal("test_mapping must not save or import")
	}
	// An invalid mapping is a tool error the model can read and fix.
	rs := session(t, a, call(1, "test_mapping", map[string]any{"path": sample, "mapping": map[string]any{"name": "Bad Name"}}))
	var cr callResult
	json.Unmarshal(rs[0].Result, &cr)
	if !cr.IsError || !strings.Contains(cr.Content[0].Text, "name must be") {
		t.Fatalf("invalid mapping: %+v", cr)
	}
	// After the person saves it, list_profiles shows it as theirs.
	if _, err := a.SaveMapping(spec, sample, mustReadFile(t, sample)); err != nil {
		t.Fatal(err)
	}
	var ps struct {
		Profiles []struct {
			Name   string `json:"name"`
			Custom bool   `json:"custom"`
		} `json:"profiles"`
	}
	callOK(t, a, "list_profiles", map[string]any{}, &ps)
	found := false
	for _, p := range ps.Profiles {
		found = found || (p.Name == "examplebank" && p.Custom)
	}
	if !found {
		t.Fatal("list_profiles should include the saved format as custom")
	}
}

func mustReadFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
