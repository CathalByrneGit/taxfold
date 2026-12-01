package web

import (
	"bytes"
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
	if w := do(h, httptest.NewRequest("GET", "/", nil)); w.Code != http.StatusUnauthorized {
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
	post := authed(s, httptest.NewRequest("POST", "/review/apply", nil))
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
	req := authed(s, httptest.NewRequest("POST", "/import", &body))
	req.Header.Set("Content-Type", mw.FormDataContentType())
	w := do(h, req)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "aib, 4 records") {
		t.Fatalf("import: %d %s", w.Code, w.Body.String())
	}

	w = do(h, authed(s, httptest.NewRequest("GET", "/?year=2026", nil)))
	page := w.Body.String()
	for _, want := range []string{"File your 2026 CGT return", "Chargeable gains", "Not tax advice", "Explain"} {
		if !strings.Contains(page, want) {
			t.Errorf("dashboard missing %q", want)
		}
	}

	w = do(h, authed(s, httptest.NewRequest("GET", "/explain?year=2026&id=cgt.gains", nil)))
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
	w := do(h, authed(s, httptest.NewRequest("GET", "/deadlines", nil)))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "deemed disposal") || !strings.Contains(w.Body.String(), `href="/deadlines.ics"`) {
		t.Fatalf("deadlines page: %d\n%s", w.Code, w.Body.String())
	}
	w = do(h, authed(s, httptest.NewRequest("GET", "/deadlines.ics", nil)))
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
	w := do(h, authed(s, httptest.NewRequest("GET", "/checks?year=2026", nil)))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "No records in 2026") {
		t.Fatalf("empty checks page: %d", w.Code)
	}
	if _, err := s.a.Import("revolut.csv", mustRead(t, "revolut_2026.csv"), ""); err != nil {
		t.Fatal(err)
	}
	w = do(h, authed(s, httptest.NewRequest("GET", "/checks?year=2026", nil)))
	body := w.Body.String()
	if w.Code != http.StatusOK || !strings.Contains(body, "Things to look at") || !strings.Contains(body, "has no matching payment") || !strings.Contains(body, "Show record") {
		t.Fatalf("checks page: %d\n%s", w.Code, body)
	}
}
