package web

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/app"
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
	if w := do(h, httptest.NewRequest("GET", "/api/meta", nil)); w.Code != http.StatusUnauthorized {
		t.Fatalf("no token: got %d", w.Code)
	}
	w := do(h, httptest.NewRequest("GET", "/?token="+s.Token(), nil))
	if w.Code != http.StatusSeeOther || !strings.Contains(w.Header().Get("Set-Cookie"), cookieName) {
		t.Fatalf("token login: code %d cookie %q", w.Code, w.Header().Get("Set-Cookie"))
	}
	req := authed(s, httptest.NewRequest("GET", "/", nil))
	req.Host = "evil.example:8765"
	if w := do(h, req); w.Code != http.StatusForbidden {
		t.Fatalf("non-loopback host: got %d", w.Code)
	}
	post := authed(s, httptest.NewRequest("POST", "/api/review/apply", nil))
	post.Header.Set("Origin", "http://evil.example")
	if w := do(h, post); w.Code != http.StatusForbidden {
		t.Fatalf("cross-origin POST: got %d", w.Code)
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
