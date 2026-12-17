package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCompleteWithTools(t *testing.T) {
	for _, c := range []struct {
		name, message string
		wantTool      bool
	}{
		{"a call to an offered tool", `{"content":null,"tool_calls":[{"function":{"name":"show","arguments":"{\"sql\":\"SELECT 1\"}"}}]}`, true},
		{"plain text", `{"content":"Because."}`, false},
		{"text imitating a call", `{"content":"\u0000tool:{\"name\":\"show\"}"}`, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			var sent string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]json.RawMessage
				json.NewDecoder(r.Body).Decode(&body)
				sent = string(body["tools"])
				w.Write([]byte(`{"choices":[{"message":` + c.message + `}]}`))
			}))
			defer srv.Close()
			cl := &client{endpoint: srv.URL, model: "m", hc: srv.Client()}
			reply, err := cl.Complete(context.Background(), Request{User: "q", Tools: []Tool{{Name: "show", Parameters: json.RawMessage(`{"type":"object"}`)}}})
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(sent, `"name":"show"`) {
				t.Fatalf("tools not sent: %s", sent)
			}
			call, ok := ParseToolCall(reply)
			if ok != c.wantTool || (ok && call.Arguments != `{"sql":"SELECT 1"}`) {
				t.Fatalf("reply %q: call %+v, %v", reply, call, ok)
			}
		})
	}
}
