package app

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/model"
)

// fakeModel is an OpenAI-compatible server that replies with reply and
// remembers what it was sent.
type fakeModel struct {
	srv      *httptest.Server
	reply    string
	status   int
	requests []string
}

func newFakeModel(t *testing.T) *fakeModel {
	f := &fakeModel{status: 200}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		f.requests = append(f.requests, string(b))
		w.WriteHeader(f.status)
		out, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"role": "assistant", "content": f.reply}}}})
		w.Write(out)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func suggestApp(t *testing.T, endpoint string, enabled bool) *App {
	t.Helper()
	a, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	a.Now = at("2026-12-01")
	set := a.S.Settings()
	set.Model = model.ModelSettings{Enabled: enabled, Provider: "openai", Name: "fake-model", Endpoint: endpoint}
	if err := a.S.UpdateSettings(set); err != nil {
		t.Fatal(err)
	}
	return a
}

func TestSuggestMapping(t *testing.T) {
	spec := string(mappingFile(t, "examplebank.json"))
	sample := mappingFile(t, "examplebank_2026.csv")
	wrongDate := strings.Replace(spec, `"D MMM YYYY"`, `"DD/MM/YYYY"`, 1)
	for _, c := range []struct {
		name       string
		reply      string
		status     int
		wantErr    bool
		ok         bool   // proposal passed the test
		invalid    string // part of Invalid, if the proposal is unusable
		rowErrors  int
		outcomeErr bool
	}{
		{name: "good proposal in prose and fences", reply: "Here is the mapping:\n```json\n" + spec + "\n```", ok: true},
		{name: "wrong date format is caught", reply: wrongDate, rowErrors: 5},
		{name: "made-up field is refused", reply: strings.Replace(spec, `"notes"`, `"colour": "blue", "notes"`, 1), invalid: "unknown field"},
		{name: "not JSON", reply: "Sorry, I can't help with that.", invalid: "no JSON object"},
		{name: "server error", reply: "", status: 500, wantErr: true, outcomeErr: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFakeModel(t)
			f.reply = c.reply
			if c.status != 0 {
				f.status = c.status
			}
			a := suggestApp(t, f.srv.URL, true)
			prep, err := a.PrepareSuggestion("examplebank_2026.csv", sample)
			if err != nil || prep.Blocked != "" || !prep.Local || len(f.requests) != 0 {
				t.Fatalf("prepare: %+v, %v, %d requests", prep, err, len(f.requests))
			}
			sg, err := a.SendSuggestion(context.Background(), "examplebank_2026.csv", sample)
			if (err != nil) != c.wantErr {
				t.Fatalf("send err = %v", err)
			}
			if len(f.requests) != 1 || strings.Contains(f.requests[0], "IE00EXMP") {
				t.Fatalf("expected one redacted request, got %d", len(f.requests))
			}
			calls := a.S.ModelCalls()
			if len(calls) != 1 || calls[0].PromptSHA256 != prep.Prompt.SHA256 || calls[0].RowsSent != 5 ||
				calls[0].Model != "fake-model" || calls[0].FileSHA256 != prep.FileSHA256 {
				t.Fatalf("evidence = %+v", calls)
			}
			if (calls[0].Outcome != "ok") != c.outcomeErr || (calls[0].ReplySHA256 == "") != c.outcomeErr {
				t.Fatalf("evidence outcome = %+v", calls[0])
			}
			if len(a.Mappings()) != 0 || len(a.S.Files()) != 0 {
				t.Fatal("a suggestion must never save a mapping or import")
			}
			if c.wantErr {
				return
			}
			if c.invalid != "" {
				if !strings.Contains(sg.Invalid, c.invalid) || sg.Test != nil {
					t.Fatalf("invalid = %q, test %+v", sg.Invalid, sg.Test)
				}
				return
			}
			if sg.Test == nil || sg.Test.OK != c.ok || len(sg.Test.RowErrors) != c.rowErrors || sg.NextSteps == "" {
				t.Fatalf("test = %+v", sg.Test)
			}
		})
	}
}

func TestSuggestBlocked(t *testing.T) {
	sample := mappingFile(t, "examplebank_2026.csv")
	f := newFakeModel(t)
	for _, c := range []struct {
		name     string
		endpoint string
		enabled  bool
		want     string
	}{
		{"off", f.srv.URL, false, "off"},
		{"remote without opt-in", "https://models.example.com", true, "own opt-in"},
	} {
		a := suggestApp(t, c.endpoint, c.enabled)
		prep, err := a.PrepareSuggestion("x.csv", sample)
		if err != nil || !strings.Contains(prep.Blocked, c.want) || prep.Prompt == nil {
			t.Fatalf("%s: prepare = %+v, %v (the preview still shows the prompt)", c.name, prep, err)
		}
		if _, err := a.SendSuggestion(context.Background(), "x.csv", sample); err == nil || !strings.Contains(err.Error(), "not sent") {
			t.Fatalf("%s: send err = %v", c.name, err)
		}
		if len(a.S.ModelCalls()) != 0 {
			t.Fatalf("%s: nothing was sent, so nothing is logged", c.name)
		}
	}
	if len(f.requests) != 0 {
		t.Fatalf("blocked suggestions reached the model %d time(s)", len(f.requests))
	}
}

func TestSetModelAndStatus(t *testing.T) {
	a := suggestApp(t, "", false)
	if st := a.ModelStatus(); st.Blocked == "" || st.Enabled {
		t.Fatalf("default status = %+v", st)
	}
	if err := a.SetModel(model.ModelSettings{Enabled: true, Provider: "OpenAI", Name: " qwen3-4b "}); err != nil {
		t.Fatal(err)
	}
	st := a.ModelStatus()
	if st.Blocked != "" || !st.Local || st.ResolvedEndpoint != "http://127.0.0.1:8080" || st.Name != "qwen3-4b" || st.Provider != "openai" {
		t.Fatalf("status = %+v", st)
	}
	// A remote endpoint without opt-in is saved but blocked, with the reason.
	if err := a.SetModel(model.ModelSettings{Enabled: true, Provider: "openai", Name: "m", Endpoint: "https://api.example.com"}); err != nil {
		t.Fatal(err)
	}
	if st := a.ModelStatus(); !strings.Contains(st.Blocked, "opt-in") {
		t.Fatalf("remote without opt-in: %+v", st)
	}
	if err := a.SetModel(model.ModelSettings{Enabled: true, Provider: "openai", Name: "m", Endpoint: "https://api.example.com", CloudProvider: "Example AI", KeyEnv: "EXAMPLE_KEY"}); err != nil {
		t.Fatal(err)
	}
	if st := a.ModelStatus(); st.Blocked != "" || st.Local {
		t.Fatalf("remote with opt-in: %+v", st)
	}
	for _, bad := range []model.ModelSettings{{Provider: "acme"}, {Provider: "openai", KeyEnv: "sk-live-123 456"}} {
		if err := a.SetModel(bad); err == nil {
			t.Errorf("SetModel(%+v) should fail", bad)
		}
	}
}
