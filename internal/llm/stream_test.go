package llm

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/model"
)

func TestCompleteStreams(t *testing.T) {
	text := func(s string) string { return `data: {"choices":[{"delta":{"content":"` + s + `"}}]}` + "\n\n" }
	call := func(index, name, args string) string {
		return `data: {"choices":[{"delta":{"tool_calls":[{"index":` + index + `,"function":{"name":"` + name + `","arguments":"` + args + `"}}]}}]}` + "\n\n"
	}
	done := "data: [DONE]\n\n"
	for _, c := range []struct {
		name, body string
		pieces     []string
		want       string
		calls      []ToolCall
		wantErr    string
	}{
		{"text in pieces", text("DIRT ") + text("is a tax.") + done, []string{"DIRT ", "is a tax."}, "DIRT is a tax.", nil, ""},
		{"a tool call in fragments", call("0", "show", "{\\\"sql\\\":") + call("0", "", "1}") + done, nil, "", []ToolCall{{"show", `{"sql":1}`}}, ""},
		{"two tool calls", call("0", "whatif", "{}") + call("1", "whatif", "{}") + done, nil, "", []ToolCall{{"whatif", "{}"}, {"whatif", "{}"}}, ""},
		{"cut off", text("You owe"), []string{"You owe"}, "", nil, "stopped before it was finished"},
		{"server error", `data: {"error":{"message":"out of memory"}}` + "\n\n", nil, "", nil, "out of memory"},
	} {
		t.Run(c.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				w.Write([]byte(c.body))
			}))
			defer srv.Close()
			client, err := New(model.ModelSettings{Enabled: true, Provider: "openai", Name: "m", Endpoint: srv.URL}, func(string) string { return "" }, nil)
			if err != nil {
				t.Fatal(err)
			}
			var pieces []string
			got, err := client.Complete(context.Background(), Request{User: "q", Tools: []Tool{{Name: "show", Parameters: []byte(`{}`)}}, OnText: func(s string) { pieces = append(pieces, s) }})
			if c.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) {
					t.Fatalf("err = %v, want %q", err, c.wantErr)
				}
				return
			}
			if err != nil || !reflect.DeepEqual(pieces, c.pieces) {
				t.Fatalf("err = %v, pieces = %q", err, pieces)
			}
			if c.calls != nil {
				if calls, ok := ParseToolCalls(got); !ok || !reflect.DeepEqual(calls, c.calls) {
					t.Fatalf("calls = %+v", calls)
				}
			} else if got != c.want {
				t.Fatalf("got %q, want %q", got, c.want)
			}
		})
	}
}
