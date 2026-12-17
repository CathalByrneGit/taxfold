package llm

import (
	"context"
	"net/http"
	"testing"
)

func TestSystemOne(t *testing.T) {
	q := Choice{State: "x", Options: map[string]string{"interest": "", "unknown": ""}}
	for _, c := range []struct {
		name, reply string
		status      int
		want        string
	}{
		{"picks", `{"answers":{"q":{"choice":"interest","probabilities":{"interest":0.82,"unknown":0.18}}}}`, 200, "interest"},
		{"not offered", `{"answers":{"q":{"choice":"salary"}}}`, 200, ""},
		{"old llama.cpp", `not found`, 404, ""},
		{"bad json", `<html>`, 200, ""},
	} {
		var got seen
		srv := fakeServer(t, c.reply, c.status, &got)
		p, err := systemOne(context.Background(), http.DefaultClient, srv.URL, "k", q)
		if (err != nil) != (c.want == "") || p.Option != c.want {
			t.Errorf("%s: %+v, %v", c.name, p, err)
		}
		if got.path != "/v1/systemone" || got.auth != "Bearer k" {
			t.Errorf("%s: request %+v", c.name, got)
		}
	}
}
