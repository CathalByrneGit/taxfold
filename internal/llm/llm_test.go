package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/model"
)

func TestDefaultEndpoint(t *testing.T) {
	old := llamaServeRunning
	defer func() { llamaServeRunning = old }()
	for running, want := range map[bool]string{false: "http://127.0.0.1:8080", true: "http://127.0.0.1:9931"} {
		llamaServeRunning = func() bool { return running }
		if got, err := Resolve(model.ModelSettings{Enabled: true, Provider: "openai", Name: "m"}); err != nil || got != want {
			t.Errorf("llama serve running=%v: got %q, %v; want %q", running, got, err, want)
		}
		own := "http://127.0.0.1:1234"
		if got, _ := Resolve(model.ModelSettings{Enabled: true, Provider: "openai", Name: "m", Endpoint: own}); got != own {
			t.Errorf("an endpoint the person set must win, got %q", got)
		}
	}
}

func TestResolvePolicy(t *testing.T) {
	old := llamaServeRunning
	defer func() { llamaServeRunning = old }()
	llamaServeRunning = func() bool { return false }
	on := func(m model.ModelSettings) model.ModelSettings { m.Enabled = true; return m }
	for _, c := range []struct {
		name    string
		cfg     model.ModelSettings
		want    string // endpoint, or "" if refused
		errPart string
	}{
		{"off", model.ModelSettings{Provider: "openai", Name: "m"}, "", "off"},
		{"openai default", on(model.ModelSettings{Provider: "openai", Name: "m"}), "http://127.0.0.1:8080", ""},
		{"localhost", on(model.ModelSettings{Provider: "openai", Name: "m", Endpoint: "http://localhost:1234/"}), "http://localhost:1234", ""},
		{"ipv6 loopback", on(model.ModelSettings{Provider: "openai", Name: "m", Endpoint: "http://[::1]:8080"}), "http://[::1]:8080", ""},
		{"unknown provider", on(model.ModelSettings{Provider: "acme", Name: "m"}), "", "must be openai"},
		{"no name", on(model.ModelSettings{Provider: "openai"}), "", "model name"},
		{"remote without opt-in", on(model.ModelSettings{Provider: "openai", Name: "m", Endpoint: "https://api.example.com"}), "", "own opt-in"},
		{"remote with opt-in", on(model.ModelSettings{Provider: "openai", Name: "m", Endpoint: "https://api.example.com", CloudProvider: "Example AI"}), "https://api.example.com", ""},
		{"remote over http", on(model.ModelSettings{Provider: "openai", Name: "m", Endpoint: "http://api.example.com", CloudProvider: "Example AI"}), "", "https"},
		{"LAN address is remote", on(model.ModelSettings{Provider: "openai", Name: "m", Endpoint: "http://192.168.1.5:8080"}), "", "own opt-in"},
		{"name resolving locally is still remote", on(model.ModelSettings{Provider: "openai", Name: "m", Endpoint: "http://my-box.local:8080"}), "", "own opt-in"},
		{"credentials in URL", on(model.ModelSettings{Provider: "openai", Name: "m", Endpoint: "http://u:p@127.0.0.1:8080"}), "", "username"},
		{"not a URL", on(model.ModelSettings{Provider: "openai", Name: "m", Endpoint: "127.0.0.1:8080"}), "", "http or https"},
		{"file scheme", on(model.ModelSettings{Provider: "openai", Name: "m", Endpoint: "file:///etc/passwd"}), "", "http or https"},
	} {
		got, err := Resolve(c.cfg)
		if c.errPart != "" {
			if err == nil || !strings.Contains(err.Error(), c.errPart) {
				t.Errorf("%s: err = %v, want %q", c.name, err, c.errPart)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Errorf("%s: got %q, %v; want %q", c.name, got, err, c.want)
		}
	}
}

func TestIsLocal(t *testing.T) {
	for raw, want := range map[string]bool{
		"http://127.0.0.1:1": true, "http://127.8.9.10": true, "http://[::1]:2": true, "http://LOCALHOST": true,
		"http://10.0.0.1": false, "http://example.com": false, "http://127.0.0.1.example.com": false,
	} {
		u, _ := url.Parse(raw)
		if IsLocal(u) != want {
			t.Errorf("IsLocal(%s) = %v", raw, !want)
		}
	}
}

type seen struct {
	path, auth string
	body       map[string]any
}

func fakeServer(t *testing.T, reply string, status int, got *seen) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.path, got.auth = r.URL.Path, r.Header.Get("Authorization")
		b, _ := io.ReadAll(r.Body)
		json.Unmarshal(b, &got.body)
		w.WriteHeader(status)
		io.WriteString(w, reply)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestClients(t *testing.T) {
	req := Request{System: "sys", User: "hello"}
	for _, c := range []struct {
		provider, reply, path string
	}{
		{"openai", `{"choices":[{"message":{"role":"assistant","content":"{\"a\":1}"}}]}`, "/v1/chat/completions"},
	} {
		var got seen
		srv := fakeServer(t, c.reply, 200, &got)
		cl, err := New(model.ModelSettings{Enabled: true, Provider: c.provider, Name: "test-model", Endpoint: srv.URL, KeyEnv: "K"},
			func(string) string { return "secret" }, nil)
		if err != nil {
			t.Fatal(err)
		}
		text, err := cl.Complete(context.Background(), req)
		if err != nil || text != `{"a":1}` {
			t.Fatalf("%s: %q, %v", c.provider, text, err)
		}
		msgs, _ := got.body["messages"].([]any)
		if got.path != c.path || got.body["model"] != "test-model" || len(msgs) != 2 || got.auth != "Bearer secret" {
			t.Errorf("%s: request %+v", c.provider, got)
		}
		if cl.Model() != "test-model" || cl.Endpoint() != srv.URL {
			t.Errorf("%s: identity %s %s", c.provider, cl.Model(), cl.Endpoint())
		}
	}
}

func TestClientFailures(t *testing.T) {
	cfg := func(ep string) model.ModelSettings {
		return model.ModelSettings{Enabled: true, Provider: "openai", Name: "m", Endpoint: ep}
	}
	for _, c := range []struct {
		name, reply string
		status      int
		want        string
	}{
		{"http error", "model not found\nmore", 404, "HTTP 404: model not found"},
		{"not json", "<html>", 200, "unreadable reply"},
		{"empty", `{"choices":[{"message":{"content":"  "}}]}`, 200, "empty reply"},
		{"too big", `{"choices":[{"message":{"content":"` + strings.Repeat("a", maxReplySize) + `"}}]}`, 200, "reply over"},
	} {
		var got seen
		srv := fakeServer(t, c.reply, c.status, &got)
		cl, _ := New(cfg(srv.URL), nil, nil)
		if _, err := cl.Complete(context.Background(), Request{}); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want %q", c.name, err, c.want)
		}
	}
	// A local server must not be able to redirect the prompt elsewhere.
	hits := 0
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits++ }))
	defer elsewhere.Close()
	redirector := httptest.NewServer(http.RedirectHandler(elsewhere.URL+"/v1/chat/completions", http.StatusTemporaryRedirect))
	defer redirector.Close()
	cl, _ := New(cfg(redirector.URL), nil, nil)
	if _, err := cl.Complete(context.Background(), Request{}); err == nil || !strings.Contains(err.Error(), "redirect") || hits != 0 {
		t.Errorf("redirect: err = %v, hits = %d", err, hits)
	}
	if _, err := New(model.ModelSettings{Enabled: true, Provider: "openai", Name: "m", KeyEnv: "EMPTY"}, func(string) string { return "" }, nil); err == nil {
		t.Error("an empty key variable must be an error")
	}
}

func TestExtractJSON(t *testing.T) {
	for in, want := range map[string]string{
		`{"a":1}`:                           `{"a":1}`,
		"```json\n{\"a\": {\"b\": 2}}\n```": `{"a": {"b": 2}}`,
		"Here you go:\n{\"a\":1}\nThanks.":  `{"a":1}`,
	} {
		if got, err := ExtractJSON(in); err != nil || got != want {
			t.Errorf("ExtractJSON(%q) = %q, %v", in, got, err)
		}
	}
	for _, bad := range []string{"no json here", "{not: json}", "}{"} {
		if _, err := ExtractJSON(bad); err == nil {
			t.Errorf("ExtractJSON(%q) should fail", bad)
		}
	}
}
