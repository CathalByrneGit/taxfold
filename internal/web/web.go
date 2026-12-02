// Package web is taxfold's local web app. It binds to loopback, requires the
// random token printed at startup, and calls the same app package as the CLI
// (AGENTS.md #10). There is no business logic here.
package web

import (
	"bytes"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/CathalByrneGit/taxfold/frontend"
	"html/template"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/CathalByrneGit/taxfold/internal/app"
	"github.com/CathalByrneGit/taxfold/internal/juris/ie"
	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/money"
	"github.com/CathalByrneGit/taxfold/internal/report"
	"github.com/CathalByrneGit/taxfold/internal/store"
)

//go:embed templates/*.html
var templatesFS embed.FS

const (
	cookieName  = "taxfold_session"
	maxUpload   = 20 << 20 // 20 MB per request
	maxFileSize = 10 << 20
)

// Server serves the web app for one store.
type Server struct {
	a     *app.App
	token string
	tmpl  map[string]*template.Template
}

// New builds a server with a fresh random token.
func New(a *app.App) (*Server, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	funcs := template.FuncMap{
		"rule":     report.Value,
		"qty":      report.Qty,
		"eur":      func(cents int64) string { return money.New(cents, "EUR").Decimal() },
		"neg":      func(m model.Record) bool { return m.Amount.Minor < 0 },
		"contains": strings.Contains,
	}
	s := &Server{a: a, token: hex.EncodeToString(b), tmpl: map[string]*template.Template{}}
	for _, page := range []string{"dashboard", "records", "review", "import", "settings", "explain", "deadlines", "checks", "formats", "values", "plan", "summary"} {
		files := []string{"templates/layout.html", "templates/inspector.html", "templates/" + page + ".html"}
		t, err := template.New("layout.html").Funcs(funcs).ParseFS(templatesFS, files...)
		if err != nil {
			return nil, fmt.Errorf("template %s: %w", page, err)
		}
		s.tmpl[page] = t
	}
	return s, nil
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
	return http.ListenAndServe(addr, s.Handler())
}

// Handler returns the routed, authenticated handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /classic/{$}", s.dashboard)
	mux.HandleFunc("GET /classic/records", s.records)
	mux.HandleFunc("POST /classic/records/kind", s.queueKind)
	mux.HandleFunc("GET /classic/review", s.review)
	mux.HandleFunc("POST /classic/review/apply", s.reviewApply)
	mux.HandleFunc("POST /classic/review/suggest", s.reviewSuggest)
	mux.HandleFunc("POST /classic/review/discard", s.reviewDiscard)
	mux.HandleFunc("GET /classic/import", s.importPage)
	mux.HandleFunc("POST /classic/import", s.importPost)
	mux.HandleFunc("POST /classic/import/scan", s.importScan)
	mux.HandleFunc("POST /classic/import/scan/rows", s.importScanRows)
	mux.HandleFunc("POST /classic/import/scan/csv", s.downloadScanRows)
	mux.HandleFunc("GET /classic/settings", s.settings)
	mux.HandleFunc("POST /classic/settings", s.settingsPost)
	mux.HandleFunc("POST /classic/settings/model", s.settingsModelPost)
	mux.HandleFunc("POST /classic/settings/fx", s.settingsFXPost)
	mux.HandleFunc("GET /classic/plan", s.plan)
	mux.HandleFunc("GET /classic/summary", s.summary)
	mux.HandleFunc("GET /classic/values", s.values)
	mux.HandleFunc("POST /classic/values/price", s.valuesPrice)
	mux.HandleFunc("POST /classic/values/reorg", s.valuesReorg)
	mux.HandleFunc("POST /classic/values/remove", s.valuesRemove)
	mux.HandleFunc("GET /classic/explain", s.explain)
	mux.HandleFunc("GET /classic/deadlines", s.deadlines)
	mux.HandleFunc("GET /classic/checks", s.checks)
	mux.HandleFunc("GET /classic/formats", s.formats)
	mux.HandleFunc("POST /classic/formats", s.formatsPost)
	mux.HandleFunc("POST /classic/formats/remove", s.formatsRemove)
	mux.HandleFunc("GET /classic/deadlines.ics", s.deadlinesICS)
	mux.HandleFunc("GET /api/report", s.apiReport)
	mux.HandleFunc("GET /api/meta", s.apiMeta)
	mux.HandleFunc("GET /api/plan", s.apiPlan)
	mux.HandleFunc("GET /api/summary", s.apiSummary)
	mux.HandleFunc("GET /api/explain", s.apiExplain)
	s.routesAPI(mux)
	mux.HandleFunc("GET /api/", func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	mux.HandleFunc("GET /classic", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/classic/", http.StatusMovedPermanently)
	})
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

type page struct {
	Title   string
	Nav     string
	Year    int
	Years   []int
	Notice  string
	Queued  int
	Error   string
	Msg     string
	Data    any
	Sel     string           // selected item shown in the inspector
	Inspect *app.Explanation // inspector content on the checklist
}

func (s *Server) render(w http.ResponseWriter, r *http.Request, name string, p page) {
	p.Nav, p.Notice, p.Queued = name, ie.Notice, len(s.a.S.Queue())
	if p.Years == nil {
		p.Years = s.a.Years()
	}
	if p.Msg == "" {
		p.Msg = r.URL.Query().Get("msg")
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := s.tmpl[name].Execute(w, p); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func (s *Server) deadlines(w http.ResponseWriter, r *http.Request) {
	cal, err := s.a.Deadlines()
	p := page{Title: "Deadlines", Year: s.year(r), Data: cal}
	if err != nil {
		p.Error = err.Error()
	}
	s.render(w, r, "deadlines", p)
}

func (s *Server) checks(w http.ResponseWriter, r *http.Request) {
	y := s.year(r)
	s.render(w, r, "checks", page{Title: fmt.Sprintf("Checks %d", y), Year: y, Data: s.a.Checks(y)})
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

func (s *Server) year(r *http.Request) int {
	if y, err := strconv.Atoi(r.URL.Query().Get("year")); err == nil && y > 0 {
		return y
	}
	return s.a.Years()[0]
}

func (s *Server) dashboard(w http.ResponseWriter, r *http.Request) {
	y := s.year(r)
	res, err := s.a.Report(y)
	p := page{Title: fmt.Sprintf("Tax year %d", y), Year: y, Data: res}
	if err != nil {
		p.Error = err.Error()
	}
	if id := r.URL.Query().Get("fig"); id != "" && err == nil {
		if ex, err := s.a.Explain(y, id); err == nil {
			p.Sel, p.Inspect = id, ex
		}
	}
	s.render(w, r, "dashboard", p)
}

func (s *Server) records(w http.ResponseWriter, r *http.Request) {
	y := s.year(r)
	kind := r.URL.Query().Get("kind")
	recs := s.a.RecordsIn(y, model.Kind(kind))
	queued := map[string]model.Kind{}
	for _, e := range s.a.S.Queue() {
		queued[e.RecordID] = e.To
	}
	sel := r.URL.Query().Get("sel")
	var selected any
	if rec, ok := s.a.S.Record(sel); ok {
		selected = rec
	}
	s.render(w, r, "records", page{Title: fmt.Sprintf("Records %d", y), Year: y, Sel: sel, Data: map[string]any{
		"Records": recs, "Kinds": model.Kinds, "Kind": kind, "Queued": queued, "Trades": s.a.TradesIn(y), "Selected": selected,
	}})
}

func (s *Server) queueKind(w http.ResponseWriter, r *http.Request) {
	if err := s.a.QueueKind(r.FormValue("id"), r.FormValue("kind")); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	back := "/classic/records?year=" + r.FormValue("year")
	if f := r.FormValue("filter"); f != "" {
		back += "&kind=" + f
	}
	http.Redirect(w, r, back+"&sel="+r.FormValue("id")+"#detail", http.StatusSeeOther)
}

type reviewRow struct {
	Edit   store.Edit
	Record model.Record
}

type reviewData struct {
	Rows    []reviewRow
	Unknown int // unclassified, unqueued records in the year
	Model   app.ModelStatus
	Run     *app.KindRun
}

func (s *Server) reviewPage(r *http.Request, y int) page {
	d := reviewData{Model: s.a.ModelStatus()}
	for _, e := range s.a.S.Queue() {
		rec, _ := s.a.S.Record(e.RecordID)
		d.Rows = append(d.Rows, reviewRow{e, rec})
	}
	for _, rec := range s.a.RecordsIn(y, model.KindUnknown) {
		queued := false
		for _, row := range d.Rows {
			queued = queued || row.Edit.RecordID == rec.ID
		}
		if !queued {
			d.Unknown++
		}
	}
	return page{Title: "Review changes", Year: y, Data: d}
}

func (s *Server) review(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, "review", s.reviewPage(r, s.year(r)))
}

// reviewSuggest previews or sends a request for kind suggestions. Usable
// suggestions are queued; the person still applies or discards them.
func (s *Server) reviewSuggest(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	y := s.year(r)
	if v, err := strconv.Atoi(r.FormValue("year")); err == nil && v > 0 {
		y = v
	}
	var run *app.KindRun
	var err error
	if r.FormValue("action") == "send" {
		run, err = s.a.SendKindSuggestions(r.Context(), y)
	} else {
		run, err = s.a.PrepareKindSuggestions(y)
	}
	p := s.reviewPage(r, y)
	d := p.Data.(reviewData)
	d.Run = run
	p.Data = d
	if err != nil {
		p.Error = err.Error()
	}
	s.render(w, r, "review", p)
}

func (s *Server) reviewApply(w http.ResponseWriter, r *http.Request) {
	n, err := s.a.S.ApplyQueue()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/classic/?msg=Applied+%d+change(s)", n), http.StatusSeeOther)
}

func (s *Server) reviewDiscard(w http.ResponseWriter, r *http.Request) {
	if err := s.a.S.DiscardQueue(); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/classic/review?msg=Discarded+queued+changes", http.StatusSeeOther)
}

type scanData struct {
	E      *app.Extraction
	PDF    string // the PDF carried between preview and send (base64)
	Name   string
	CSVB64 string
}

func (s *Server) importData(scan *scanData) map[string]any {
	return map[string]any{"Profiles": s.a.Profiles(), "Files": s.a.S.Files(), "Model": s.a.ModelStatus(), "Scan": scan}
}

// importScan previews or sends a scanned PDF statement to the local model.
func (s *Server) importScan(w http.ResponseWriter, r *http.Request) {
	p := page{Title: "Import"}
	sd := &scanData{}
	defer func() {
		p.Data = s.importData(sd)
		s.render(w, r, "import", p)
	}()
	r.Body = http.MaxBytesReader(w, r.Body, maxUpload)
	if err := r.ParseMultipartForm(maxUpload); err != nil {
		p.Error = "Upload too large or malformed: " + err.Error()
		return
	}
	var raw []byte
	if fhs := r.MultipartForm.File["pdf"]; len(fhs) > 0 && fhs[0].Size > 0 {
		f, err := fhs[0].Open()
		if err == nil {
			raw, err = io.ReadAll(io.LimitReader(f, maxFileSize+1))
			f.Close()
		}
		if err != nil || len(raw) > maxFileSize {
			p.Error = "could not read the PDF (the limit is 10 MB)"
			return
		}
		sd.Name = fhs[0].Filename
	} else if b := r.FormValue("pdf_b64"); b != "" {
		var err error
		if raw, err = base64.StdEncoding.DecodeString(b); err != nil {
			p.Error = "attach the PDF again"
			return
		}
		sd.Name = r.FormValue("pdf_name")
	} else {
		p.Error = "attach a scanned PDF statement"
		return
	}
	sd.PDF = base64.StdEncoding.EncodeToString(raw)
	var err error
	if r.FormValue("action") == "send" {
		sd.E, err = s.a.SendExtraction(r.Context(), sd.Name, raw)
		if sd.E != nil && sd.E.CSV != "" {
			sd.CSVB64 = base64.StdEncoding.EncodeToString([]byte(sd.E.CSV))
		}
	} else {
		sd.E, err = s.a.PrepareExtraction(sd.Name, raw)
	}
	if err != nil {
		p.Error = err.Error()
	}
}

// scanCSV returns checked rows from a scan, either to import or to download.
func (s *Server) scanCSV(r *http.Request) ([]byte, string, error) {
	if err := r.ParseForm(); err != nil {
		return nil, "", err
	}
	raw, err := base64.StdEncoding.DecodeString(r.FormValue("csv_b64"))
	if err != nil || len(raw) == 0 {
		return nil, "", fmt.Errorf("no rows to use; read the PDF again")
	}
	name := filepath.Base(r.FormValue("csv_name"))
	if name == "." || name == "/" || name == "" {
		name = "statement.extracted.csv"
	}
	return raw, name, nil
}

func (s *Server) importScanRows(w http.ResponseWriter, r *http.Request) {
	raw, name, err := s.scanCSV(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	o, err := s.a.ImportExtraction(name, raw)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	msg := fmt.Sprintf("%s: imported %d rows read from the scan (check them on the Records page)", name, len(o.Result.Records))
	if o.Duplicate {
		msg = name + ": already imported"
	}
	http.Redirect(w, r, "/classic/import?msg="+url.QueryEscape(msg), http.StatusSeeOther)
}

func (s *Server) downloadScanRows(w http.ResponseWriter, r *http.Request) {
	raw, name, err := s.scanCSV(r)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
	w.Write(raw)
}

func (s *Server) importPage(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, "import", page{Title: "Import", Data: s.importData(nil)})
}

func (s *Server) importPost(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUpload)
	if err := r.ParseMultipartForm(maxUpload); err != nil {
		s.render(w, r, "import", page{Title: "Import", Error: "Upload too large or malformed: " + err.Error(),
			Data: s.importData(nil)})
		return
	}
	var msgs []string
	var errs []string
	for _, fh := range r.MultipartForm.File["files"] {
		if fh.Size > maxFileSize {
			errs = append(errs, fh.Filename+": file too large")
			continue
		}
		f, err := fh.Open()
		if err != nil {
			errs = append(errs, fh.Filename+": "+err.Error())
			continue
		}
		raw, err := io.ReadAll(f)
		f.Close()
		if err != nil {
			errs = append(errs, fh.Filename+": "+err.Error())
			continue
		}
		o, err := s.a.Import(fh.Filename, raw, r.FormValue("profile"))
		switch {
		case err != nil:
			errs = append(errs, fh.Filename+": "+err.Error())
		case o.Duplicate:
			msgs = append(msgs, fh.Filename+": already imported")
		default:
			m := fmt.Sprintf("%s: %s, %d records, %d trades", fh.Filename, o.Result.Profile, len(o.Result.Records), len(o.Result.Trades))
			if !o.Result.Verified {
				m += " (unverified format: check the rows)"
			}
			msgs = append(msgs, m)
		}
	}
	s.render(w, r, "import", page{Title: "Import", Msg: strings.Join(msgs, " · "), Error: strings.Join(errs, " · "),
		Data: s.importData(nil)})
}

// maxCarriedSample is the largest sample file carried in the page between
// "Test" and "Save format", so the person need not attach it again.
const maxCarriedSample = 1 << 20

type formatsData struct {
	Mappings   []app.MappingInfo
	Spec       string
	SampleName string
	SampleB64  string // set after a test when the sample is small enough to carry
	Test       *app.MappingTest
	Saved      bool
	Suggestion *app.Suggestion
	Model      app.ModelStatus
}

func (s *Server) formats(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, "formats", page{Title: "Formats", Year: s.year(r), Data: formatsData{Mappings: s.a.Mappings(), Model: s.a.ModelStatus()}})
}

func (s *Server) formatsPost(w http.ResponseWriter, r *http.Request) {
	d := formatsData{}
	p := page{Title: "Formats", Year: s.year(r)}
	defer func() {
		d.Mappings, d.Model = s.a.Mappings(), s.a.ModelStatus()
		p.Data = d
		s.render(w, r, "formats", p)
	}()
	r.Body = http.MaxBytesReader(w, r.Body, maxUpload)
	if err := r.ParseMultipartForm(maxUpload); err != nil {
		p.Error = "Upload too large or malformed: " + err.Error()
		return
	}
	d.Spec = r.FormValue("spec")
	raw, name, err := sampleFile(r)
	if err != nil {
		p.Error = err.Error()
		return
	}
	d.SampleName = name
	if len(raw) <= maxCarriedSample {
		d.SampleB64 = base64.StdEncoding.EncodeToString(raw)
	}
	switch action := r.FormValue("action"); action {
	case "preview":
		d.Suggestion, err = s.a.PrepareSuggestion(name, raw)
	case "suggest":
		d.Suggestion, err = s.a.SendSuggestion(r.Context(), name, raw)
		if d.Suggestion != nil && d.Suggestion.Spec != "" {
			d.Spec, d.Test = d.Suggestion.Spec, d.Suggestion.Test
		}
	default:
		if strings.TrimSpace(d.Spec) == "" {
			p.Error = "paste or write a mapping first, or ask your model to suggest one"
			return
		}
		if action == "save" {
			d.Test, err = s.a.SaveMapping([]byte(d.Spec), name, raw)
			if err == nil {
				d.Saved = true
				p.Msg = fmt.Sprintf("Saved %s. Files with these columns now import with it.", d.Test.Mapping)
				return
			}
		} else {
			d.Test, err = s.a.TestMapping([]byte(d.Spec), name, raw)
		}
	}
	if err != nil {
		p.Error = err.Error()
	}
}

// sampleFile returns the uploaded sample, or the one carried from a test.
func sampleFile(r *http.Request) ([]byte, string, error) {
	if fhs := r.MultipartForm.File["sample"]; len(fhs) > 0 && fhs[0].Size > 0 {
		if fhs[0].Size > maxFileSize {
			return nil, "", fmt.Errorf("%s: file too large", fhs[0].Filename)
		}
		f, err := fhs[0].Open()
		if err != nil {
			return nil, "", err
		}
		defer f.Close()
		raw, err := io.ReadAll(f)
		return raw, fhs[0].Filename, err
	}
	if b64 := r.FormValue("sample_b64"); b64 != "" {
		raw, err := base64.StdEncoding.DecodeString(b64)
		if err != nil {
			return nil, "", fmt.Errorf("attach the sample file again")
		}
		return raw, r.FormValue("sample_name"), nil
	}
	return nil, "", fmt.Errorf("attach a sample file from the bank to test the format on")
}

func (s *Server) formatsRemove(w http.ResponseWriter, r *http.Request) {
	name := r.FormValue("name")
	if err := s.a.RemoveMapping(name); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	http.Redirect(w, r, "/classic/formats?msg="+url.QueryEscape("Removed "+name+". Records it imported are kept."), http.StatusSeeOther)
}

func (s *Server) settings(w http.ResponseWriter, r *http.Request) {
	set := s.a.S.Settings()
	type inst struct {
		Name       string
		Value      model.Tri
		AssumeDIRT bool
	}
	var insts []inst
	for _, n := range s.a.Institutions() {
		v := set.DIRTAtSource[n]
		if v == "" {
			v = model.TriUnknown
		}
		insts = append(insts, inst{n, v, ie.AssumesDIRT(n)})
	}
	exit := ""
	if set.ExitTaxRateBps > 0 {
		exit = strings.TrimSuffix(app.BpsToPercent(set.ExitTaxRateBps), "%")
	}
	var lawRates []ie.Value
	for _, y := range ie.Years() {
		if r, err := ie.For(y); err == nil {
			lawRates = append(lawRates, r.ExitTaxRate)
		}
	}
	s.render(w, r, "settings", page{Title: "Settings", Data: map[string]any{"Settings": set, "Institutions": insts, "ExitRate": exit,
		"LawRates": lawRates, "Model": s.a.ModelStatus(), "FX": s.a.FXStatus(), "DividendInsts": s.dividendInsts(set), "TreatyCountries": ie.TreatyCountries()}})
}

type dividendInst struct {
	Name, Value string
}

func (s *Server) dividendInsts(set model.Settings) []dividendInst {
	out := []dividendInst{}
	for _, n := range s.a.DividendInstitutions() {
		out = append(out, dividendInst{n, set.DividendWithholding[n]})
	}
	return out
}

// settingsFXPost fetches the ECB rates (the person pressed the button) or
// uses a rates file they uploaded.
func (s *Server) settingsFXPost(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUpload)
	if err := r.ParseMultipartForm(maxUpload); err != nil {
		http.Error(w, "Upload too large or malformed: "+err.Error(), http.StatusBadRequest)
		return
	}
	var err error
	if fhs := r.MultipartForm.File["rates"]; len(fhs) > 0 && fhs[0].Size > 0 {
		var raw []byte
		f, ferr := fhs[0].Open()
		if ferr == nil {
			raw, ferr = io.ReadAll(io.LimitReader(f, maxUpload))
			f.Close()
		}
		if ferr != nil {
			http.Error(w, ferr.Error(), http.StatusBadRequest)
			return
		}
		_, err = s.a.ImportFX(fhs[0].Filename, raw)
	} else {
		_, err = s.a.UpdateFX(r.Context())
	}
	if err != nil {
		http.Redirect(w, r, "/classic/settings?msg="+url.QueryEscape("Exchange rates not updated: "+err.Error())+"#fx", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/classic/settings?msg=Exchange+rates+updated#fx", http.StatusSeeOther)
}

func (s *Server) summary(w http.ResponseWriter, r *http.Request) {
	sum, err := s.a.Summary()
	pg := page{Title: "Year by year", Year: s.year(r), Data: sum}
	if err != nil {
		pg.Error = err.Error()
	}
	s.render(w, r, "summary", pg)
}

func (s *Server) plan(w http.ResponseWriter, r *http.Request) {
	y := s.year(r)
	p, err := s.a.Plan(y)
	pg := page{Title: fmt.Sprintf("Plan %d", y), Year: y, Data: p}
	if err != nil {
		pg.Error = err.Error()
	}
	s.render(w, r, "plan", pg)
}

func (s *Server) values(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, "values", page{Title: "Values you entered", Year: s.year(r), Data: map[string]any{"Values": s.a.Values()}})
}

func (s *Server) valuesDone(w http.ResponseWriter, r *http.Request, v app.Value, err error) {
	if err != nil {
		http.Redirect(w, r, "/classic/values?msg="+url.QueryEscape("Not added: "+err.Error()), http.StatusSeeOther)
		return
	}
	msg := "Added " + v.ID + ": " + v.Summary
	if v.Reorg != nil && v.Reorg.Cash.Minor > 0 {
		msg += ". The matching cash payment, if any, is queued as sale proceeds on the Review page."
	}
	http.Redirect(w, r, "/classic/values?msg="+url.QueryEscape(msg), http.StatusSeeOther)
}

func (s *Server) valuesPrice(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	v, err := s.a.AddPrice(model.Price{Asset: r.FormValue("asset"), EUR: r.FormValue("eur"), From: r.FormValue("from"), To: r.FormValue("to"), Note: r.FormValue("note")})
	s.valuesDone(w, r, v, err)
}

func (s *Server) valuesReorg(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	v, err := s.a.AddReorgForm(r.FormValue("date"), r.FormValue("from"), r.FormValue("to"), r.FormValue("qty"),
		r.FormValue("new_value"), r.FormValue("retained_value"), r.FormValue("cash"), r.FormValue("note"))
	s.valuesDone(w, r, v, err)
}

func (s *Server) valuesRemove(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	id := r.FormValue("id")
	msg := "Removed " + id + ". It stays listed; reports no longer use it."
	if err := s.a.RemoveValue(id); err != nil {
		msg = "Not removed: " + err.Error()
	}
	http.Redirect(w, r, "/classic/values?msg="+url.QueryEscape(msg), http.StatusSeeOther)
}

func (s *Server) settingsModelPost(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	m := model.ModelSettings{
		Enabled:       r.FormValue("model_enabled") == "on",
		Provider:      r.FormValue("model_provider"),
		Endpoint:      r.FormValue("model_endpoint"),
		Name:          r.FormValue("model_name"),
		CloudProvider: r.FormValue("model_cloud"),
		KeyEnv:        r.FormValue("model_key_env"),
	}
	if err := s.a.SetModel(m); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	http.Redirect(w, r, "/classic/settings?msg=Saved+model+settings#model", http.StatusSeeOther)
}

func (s *Server) settingsPost(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	set := s.a.S.Settings()
	switch r.FormValue("marginal") {
	case "20":
		set.MarginalRateBps = 2000
	case "40":
		set.MarginalRateBps = 4000
	default:
		set.MarginalRateBps = 0
	}
	set.PAYE = r.FormValue("paye") == "on"
	if err := s.a.SetPAYEIncome(r.FormValue("paye_income")); err != nil {
		http.Redirect(w, r, "/classic/settings?msg="+url.QueryEscape("Not saved: "+err.Error()), http.StatusSeeOther)
		return
	}
	set.PAYEIncomeCents = s.a.S.Settings().PAYEIncomeCents
	switch v := model.Tri(r.FormValue("rewards_income")); v {
	case model.Yes, model.No:
		set.RewardsIncome = v
	default:
		set.RewardsIncome = ""
	}
	if v := strings.TrimSpace(r.FormValue("exit_rate")); v == "" {
		set.ExitTaxRateBps = 0
	} else {
		p, err := strconv.ParseFloat(v, 64)
		if err == nil {
			set.ExitTaxRateBps, err = app.PercentToBps(p)
		}
		if err != nil {
			http.Error(w, "exit tax rate: "+err.Error(), http.StatusBadRequest)
			return
		}
	}
	for _, n := range s.a.Institutions() {
		if v := r.FormValue("dirt:" + n); v != "" {
			t, err := app.ParseTri(v)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			set.DIRTAtSource[n] = t
		}
	}
	for _, n := range s.a.DividendInstitutions() {
		v, err := app.ParseWithholding(r.FormValue("wht:" + n))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if set.DividendWithholding == nil {
			set.DividendWithholding = map[string]string{}
		}
		if v == "" {
			delete(set.DividendWithholding, n)
		} else {
			set.DividendWithholding[n] = v
		}
	}
	if err := s.a.S.UpdateSettings(set); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/classic/settings?msg=Saved", http.StatusSeeOther)
}

func (s *Server) explain(w http.ResponseWriter, r *http.Request) {
	y := s.year(r)
	ex, err := s.a.Explain(y, r.URL.Query().Get("id"))
	p := page{Title: "Explain", Year: y, Data: ex}
	if err != nil {
		p.Error = err.Error()
	}
	s.render(w, r, "explain", p)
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
	Years   []int  `json:"years"`
	Year    int    `json:"year"`
	Queued  int    `json:"queued"`
	Notice  string `json:"notice"`
	Version string `json:"version"`
}

func (s *Server) apiMeta(w http.ResponseWriter, r *http.Request) {
	ys := s.a.Years()
	writeAPI(w, Meta{Years: ys, Year: ys[0], Queued: len(s.a.S.Queue()), Notice: ie.Notice}, nil)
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
