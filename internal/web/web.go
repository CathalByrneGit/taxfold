// Package web is taxfold's local web app. It binds to loopback, requires the
// random token printed at startup, and calls the same app package as the CLI
// (AGENTS.md #10). There is no business logic here.
package web

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/CathalByrneGit/taxfold/frontend"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/CathalByrneGit/taxfold/internal/app"
	"github.com/CathalByrneGit/taxfold/internal/juris/ie"
)

const (
	cookieName  = "taxfold_session"
	maxUpload   = 20 << 20 // 20 MB per request
	maxFileSize = 10 << 20
)

// Server serves the web app for one store.
type Server struct {
	a     *app.App
	token string
}

// New builds a server with a fresh random token.
func New(a *app.App) (*Server, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	return &Server{a: a, token: hex.EncodeToString(b)}, nil
}

// Token returns the session token (for tests and the startup message).
func (s *Server) Token() string { return s.token }

// Serve starts the web app on a loopback address.
func Serve(a *app.App, addr string, out io.Writer) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return fmt.Errorf("refusing to listen on %s: taxfold's web app is loopback-only", addr)
	}
	s, err := New(a)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "taxfold web app running. Open this link (it contains your session token):\n\n  http://%s/?token=%s\n\nPress Ctrl+C to stop.\n", addr, s.token)
	// A model loaded for the assistant must not outlive the web app.
	app.KeepModelLoaded(5 * time.Minute)
	defer app.StopModel()
	srv := &http.Server{Addr: addr, Handler: s.Handler()}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		app.StopModel()
		srv.Close()
	}()
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// Handler returns the routed, authenticated handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/report", s.apiReport)
	mux.HandleFunc("GET /api/meta", s.apiMeta)
	mux.HandleFunc("GET /api/plan", s.apiPlan)
	mux.HandleFunc("GET /api/summary", s.apiSummary)
	mux.HandleFunc("GET /api/explain", s.apiExplain)
	s.routesAPI(mux)
	mux.HandleFunc("GET /api/", func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	// Everything else is the Svelte app (it routes in the browser).
	mux.Handle("GET /", s.app())
	return s.guard(mux)
}

// guard enforces loopback Host (DNS rebinding), the session token, and same-origin POSTs.
func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(r.Host); err == nil {
			host = h
		}
		if ip := net.ParseIP(host); host != "localhost" && (ip == nil || !ip.IsLoopback()) {
			http.Error(w, "forbidden host", http.StatusForbidden)
			return
		}
		if t := r.URL.Query().Get("token"); t != "" && s.eq(t) {
			http.SetCookie(w, &http.Cookie{Name: cookieName, Value: s.token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
			q := r.URL.Query()
			q.Del("token")
			r.URL.RawQuery = q.Encode()
			http.Redirect(w, r, r.URL.String(), http.StatusSeeOther)
			return
		}
		c, err := r.Cookie(cookieName)
		if err != nil || !s.eq(c.Value) {
			http.Error(w, "taxfold: open the link printed by `taxfold serve` (it contains your session token)", http.StatusUnauthorized)
			return
		}
		if r.Method == http.MethodPost {
			if o := r.Header.Get("Origin"); o != "" && !strings.HasSuffix(o, "://"+r.Host) {
				http.Error(w, "cross-origin request refused", http.StatusForbidden)
				return
			}
		}
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'")
		w.Header().Set("X-Frame-Options", "DENY")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) eq(t string) bool {
	return subtle.ConstantTimeCompare([]byte(t), []byte(s.token)) == 1
}

func (s *Server) deadlinesICS(w http.ResponseWriter, r *http.Request) {
	cal, err := s.a.Deadlines()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	var buf bytes.Buffer
	if err := cal.ICS(&buf, time.Now()); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/calendar; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="taxfold-deadlines.ics"`)
	w.Write(buf.Bytes())
}

// evidenceZip downloads the year's evidence pack (app.EvidencePack).
func (s *Server) evidenceZip(w http.ResponseWriter, r *http.Request) {
	year := s.year(r)
	var buf bytes.Buffer
	if _, err := s.a.EvidencePack(year, &buf); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="taxfold-evidence-%d.zip"`, year))
	w.Write(buf.Bytes())
}

// apiBackup returns an encrypted backup of the profile (app.Backup). The
// passphrase comes in a JSON body, like every other write; restoring makes a
// new profile, so it stays in the CLI (taxfold restore).
func (s *Server) apiBackup(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Passphrase string `json:"passphrase"`
	}
	if err := readJSON(w, r, &in); err != nil {
		writeAPI(w, nil, err)
		return
	}
	var buf bytes.Buffer
	if _, err := s.a.Backup(&buf, []byte(in.Passphrase)); err != nil {
		writeAPI(w, nil, err)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="taxfold-backup-%s.tfbak"`, time.Now().Format("2006-01-02")))
	w.Write(buf.Bytes())
}

func (s *Server) year(r *http.Request) int {
	if y, err := strconv.Atoi(r.URL.Query().Get("year")); err == nil && y > 0 {
		return y
	}
	return s.a.Years()[0]
}

func (s *Server) apiReport(w http.ResponseWriter, r *http.Request) {
	res, err := s.a.Report(s.year(r))
	writeAPI(w, res, err)
}

// writeAPI writes v as JSON, or err as a JSON error the app can show.
func writeAPI(w http.ResponseWriter, v any, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		enc.Encode(map[string]string{"error": err.Error()})
		return
	}
	enc.Encode(v)
}

// Meta is what every page of the app needs: the years with data, the
// default year, how many changes wait in the review queue, and the notice.
type Meta struct {
	Years []int `json:"years"`
	Year  int   `json:"year"`
	// DataYears are the years with records or trades; RuleYears are the
	// years taxfold can compute tax for.
	DataYears []int  `json:"data_years"`
	RuleYears []int  `json:"rule_years"`
	Queued    int    `json:"queued"`
	Notice    string `json:"notice"`
	Version   string `json:"version"`
}

func (s *Server) apiMeta(w http.ResponseWriter, r *http.Request) {
	ys := s.a.Years()
	writeAPI(w, Meta{Years: ys, Year: ys[0], DataYears: s.a.DataYears(), RuleYears: ie.Years(), Queued: len(s.a.S.Queue()), Notice: ie.Notice}, nil)
}

func (s *Server) apiPlan(w http.ResponseWriter, r *http.Request) {
	p, err := s.a.Plan(s.year(r))
	writeAPI(w, p, err)
}

func (s *Server) apiSummary(w http.ResponseWriter, r *http.Request) {
	sum, err := s.a.Summary()
	writeAPI(w, sum, err)
}

func (s *Server) apiExplain(w http.ResponseWriter, r *http.Request) {
	e, err := s.a.Explain(s.year(r), r.URL.Query().Get("id"))
	writeAPI(w, e, err)
}

// app serves the built Svelte app. Paths that are not files get index.html,
// so the app's own routes (e.g. /plan) load it too.
func (s *Server) app() http.Handler {
	files := frontend.Files()
	fileServer := http.FileServer(http.FS(files))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/")
		if p != "" {
			if f, err := files.Open(p); err == nil {
				f.Close()
				if strings.HasPrefix(p, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable") // names carry a content hash
				}
				fileServer.ServeHTTP(w, r)
				return
			}
		}
		index, err := fs.ReadFile(files, "index.html")
		if err != nil {
			http.Error(w, "the web app was not built: run `make frontend`", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(index)
	})
}
