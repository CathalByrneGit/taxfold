package web

import (
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/CathalByrneGit/taxfold/internal/app"
	"github.com/CathalByrneGit/taxfold/internal/model"
)

// The JSON API behind the Svelte app. Every handler calls one internal/app
// function (AGENTS.md #10). Writes take JSON (Content-Type application/json,
// which a cross-site form cannot send) or, for uploads, multipart forms;
// guard() has already checked the session cookie, the Host and the Origin.

const maxJSONBody = 1 << 20

// readJSON decodes a JSON request body into v, refusing other content types
// and unknown fields.
func readJSON(w http.ResponseWriter, r *http.Request, v any) error {
	if ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); ct != "application/json" {
		return fmt.Errorf("send JSON (Content-Type: application/json)")
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxJSONBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("request: %w", err)
	}
	return nil
}

// readUpload returns one uploaded file from a multipart form, or nil.
func readUpload(r *http.Request, field string) ([]byte, string, error) {
	fhs := r.MultipartForm.File[field]
	if len(fhs) == 0 || fhs[0].Size == 0 {
		return nil, "", nil
	}
	if fhs[0].Size > maxFileSize {
		return nil, "", fmt.Errorf("%s: file too large (the limit is %d MB)", fhs[0].Filename, maxFileSize>>20)
	}
	f, err := fhs[0].Open()
	if err != nil {
		return nil, "", err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxFileSize+1))
	return raw, filepath.Base(fhs[0].Filename), err
}

func parseMultipart(w http.ResponseWriter, r *http.Request) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxUpload)
	if err := r.ParseMultipartForm(maxUpload); err != nil {
		return fmt.Errorf("upload too large or malformed: %w", err)
	}
	return nil
}

// withError is a result that may also carry an error message, for actions
// whose partial result is worth showing (a failed mapping test, a refused
// model call).
type withError struct {
	Result any    `json:"result"`
	Error  string `json:"error,omitempty"`
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func (s *Server) routesAPI(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/records", s.apiRecords)
	mux.HandleFunc("POST /api/records/kind", s.apiQueueKind)
	mux.HandleFunc("GET /api/review", s.apiReview)
	mux.HandleFunc("POST /api/review/apply", s.apiReviewApply)
	mux.HandleFunc("POST /api/review/discard", s.apiReviewDiscard)
	mux.HandleFunc("POST /api/review/drop", s.apiReviewDrop)
	mux.HandleFunc("POST /api/review/suggest", s.apiReviewSuggest)
	mux.HandleFunc("POST /api/ask", s.apiAsk)
	mux.HandleFunc("POST /api/ask/stream", s.apiAskStream)
	mux.HandleFunc("GET /api/ask/figures", s.apiAskFigures)
	mux.HandleFunc("POST /api/query", s.apiQuery)
	mux.HandleFunc("GET /api/deadlines", s.apiDeadlines)
	mux.HandleFunc("GET /api/deadlines.ics", s.deadlinesICS)
	mux.HandleFunc("GET /api/evidence.zip", s.evidenceZip)
	mux.HandleFunc("POST /api/backup", s.apiBackup)
	mux.HandleFunc("GET /api/checks", s.apiChecks)
	mux.HandleFunc("GET /api/checks/done", s.apiChecksDone)
	mux.HandleFunc("POST /api/checks/done", s.apiChecksDoneSet)
	mux.HandleFunc("GET /api/documents", s.apiDocuments)
	mux.HandleFunc("GET /api/sheet", s.apiSheet)
	mux.HandleFunc("POST /api/whatif", s.apiWhatIf)
	mux.HandleFunc("GET /api/glossary", s.apiGlossary)
	mux.HandleFunc("GET /api/reliefs", s.apiReliefs)
	mux.HandleFunc("POST /api/reliefs", s.apiReliefsAdd)
	mux.HandleFunc("GET /api/import", s.apiImportInfo)
	mux.HandleFunc("POST /api/import", s.apiImport)
	mux.HandleFunc("POST /api/import/scan", s.apiScan)
	mux.HandleFunc("POST /api/import/scan/rows", s.apiScanRows)
	mux.HandleFunc("GET /api/formats", s.apiFormats)
	mux.HandleFunc("POST /api/formats", s.apiFormatsPost)
	mux.HandleFunc("POST /api/formats/remove", s.apiFormatsRemove)
	mux.HandleFunc("GET /api/settings", s.apiSettings)
	mux.HandleFunc("POST /api/settings", s.apiSettingsPost)
	mux.HandleFunc("POST /api/settings/model", s.apiSettingsModel)
	mux.HandleFunc("POST /api/settings/fx", s.apiSettingsFX)
	mux.HandleFunc("POST /api/settings/withholding-from", s.apiWithholdingFrom)
	mux.HandleFunc("POST /api/trades/edit", s.apiTradeEdit)
	mux.HandleFunc("POST /api/whatif/many", s.apiWhatIfMany)
	mux.HandleFunc("GET /api/warnings", s.apiWarnings)
	mux.HandleFunc("GET /api/warnings/done", s.apiWarningsDone)
	mux.HandleFunc("POST /api/warnings/done", s.apiWarningsDoneSet)
	mux.HandleFunc("POST /api/warnings", s.apiWarningsSet)
	mux.HandleFunc("GET /api/prices", s.apiPrices)
	mux.HandleFunc("POST /api/prices", s.apiPricesSet)
	mux.HandleFunc("POST /api/prices/update", s.apiPricesUpdate)
	mux.HandleFunc("GET /api/prices/shares", s.apiSharePrices)
	mux.HandleFunc("POST /api/prices/shares", s.apiSharePricesSet)
	mux.HandleFunc("POST /api/prices/shares/update", s.apiSharePricesUpdate)
	mux.HandleFunc("POST /api/prices/manual", s.apiManualPrice)
	mux.HandleFunc("POST /api/metals/costs", s.apiMetalCosts)
	mux.HandleFunc("POST /api/reorgs/estimate", s.apiReorgEstimates)
	mux.HandleFunc("GET /api/files", s.apiFileView)
	mux.HandleFunc("POST /api/income", s.apiIncome)
	mux.HandleFunc("GET /api/values", s.apiValues)
	mux.HandleFunc("POST /api/values/price", s.apiValuesPrice)
	mux.HandleFunc("POST /api/values/reorg", s.apiValuesReorg)
	mux.HandleFunc("POST /api/values/savings", s.apiValuesSavings)
	mux.HandleFunc("POST /api/values/rates", s.apiValuesRates)
	mux.HandleFunc("POST /api/values/remove", s.apiValuesRemove)
}

func (s *Server) apiWithholdingFrom(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Institution string `json:"institution"`
		Year        int    `json:"year"`
		Value       string `json:"value"`
	}
	err := readJSON(w, r, &in)
	if err == nil {
		err = s.a.SetDividendWithholdingFrom(in.Institution, in.Year, in.Value)
	}
	writeAPI(w, s.a.S.Settings().DividendWithholdingFrom[in.Institution], err)
}

func (s *Server) apiTradeEdit(w http.ResponseWriter, r *http.Request) {
	var in app.TradeEditForm
	if err := readJSON(w, r, &in); err != nil {
		writeAPI(w, nil, err)
		return
	}
	v, err := s.a.EditTrade(in)
	writeAPI(w, v, err)
}

func (s *Server) apiWarningsDone(w http.ResponseWriter, r *http.Request) {
	done, err := s.a.DoneWarnings(s.year(r))
	writeAPI(w, done, err)
}

func (s *Server) apiWarningsDoneSet(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Year int    `json:"year"`
		ID   string `json:"id"`
		Done bool   `json:"done"`
	}
	if err := readJSON(w, r, &in); err != nil {
		writeAPI(w, nil, err)
		return
	}
	if err := s.a.SetWarningDone(in.Year, in.ID, in.Done); err != nil {
		writeAPI(w, nil, err)
		return
	}
	done, err := s.a.DoneWarnings(in.Year)
	writeAPI(w, done, err)
}

func (s *Server) apiWhatIfMany(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Date  string         `json:"date"`
		Sales []app.SaleForm `json:"sales"`
	}
	if err := readJSON(w, r, &in); err != nil {
		writeAPI(w, nil, err)
		return
	}
	res, err := s.a.WhatIfMany(in.Date, in.Sales)
	writeAPI(w, res, err)
}

func (s *Server) apiWarnings(w http.ResponseWriter, r *http.Request) {
	writeAPI(w, s.a.HiddenWarnings(), nil)
}

func (s *Server) apiWarningsSet(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID     string `json:"id"`
		Hidden bool   `json:"hidden"`
	}
	err := readJSON(w, r, &in)
	if err == nil {
		err = s.a.SetWarningHidden(in.ID, in.Hidden)
	}
	writeAPI(w, s.a.HiddenWarnings(), err)
}

func (s *Server) apiPrices(w http.ResponseWriter, r *http.Request) {
	writeAPI(w, s.a.LivePrices(), nil)
}

func (s *Server) apiPricesSet(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Enabled bool `json:"enabled"`
	}
	err := readJSON(w, r, &in)
	if err == nil {
		err = s.a.SetLivePrices(in.Enabled)
	}
	writeAPI(w, s.a.LivePrices(), err)
}

func (s *Server) apiPricesUpdate(w http.ResponseWriter, r *http.Request) {
	var in struct{}
	if err := readJSON(w, r, &in); err != nil {
		writeAPI(w, nil, err)
		return
	}
	lp, err := s.a.UpdateLivePrices(r.Context())
	writeAPI(w, lp, err)
}

func (s *Server) apiSharePrices(w http.ResponseWriter, r *http.Request) {
	writeAPI(w, s.a.SharePrices(), nil)
}

func (s *Server) apiSharePricesSet(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Enabled bool `json:"enabled"`
	}
	err := readJSON(w, r, &in)
	if err == nil {
		err = s.a.SetSharePrices(in.Enabled)
	}
	writeAPI(w, s.a.SharePrices(), err)
}

func (s *Server) apiSharePricesUpdate(w http.ResponseWriter, r *http.Request) {
	var in struct{}
	if err := readJSON(w, r, &in); err != nil {
		writeAPI(w, nil, err)
		return
	}
	sp, err := s.a.UpdateSharePrices(r.Context())
	writeAPI(w, sp, err)
}

// apiMetalCosts proposes a cost for each metals purchase with none, from
// Yahoo's closes on the purchase dates; with apply it also saves them as trade
// edits, each with a note saying it is an estimate.
func (s *Server) apiMetalCosts(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Apply bool `json:"apply"`
	}
	if err := readJSON(w, r, &in); err != nil {
		writeAPI(w, nil, err)
		return
	}
	var est []app.CostEstimate
	var err error
	if in.Apply {
		est, err = s.a.ApplyMetalCosts(r.Context())
	} else {
		est, err = s.a.EstimateMetalCosts(r.Context())
	}
	writeAPI(w, map[string]any{"estimates": est, "applied": in.Apply && err == nil}, err)
}

// apiReorgEstimates proposes market values for mergers that gave new shares,
// from Yahoo's close on the day; with apply it also saves them as
// reorganisations, each with a note saying it is an estimate.
func (s *Server) apiReorgEstimates(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Apply bool `json:"apply"`
	}
	if err := readJSON(w, r, &in); err != nil {
		writeAPI(w, nil, err)
		return
	}
	var res *app.ReorgEstimates
	var err error
	if in.Apply {
		res, err = s.a.ApplyReorgEstimates(r.Context())
	} else {
		res, err = s.a.EstimateReorgs(r.Context())
	}
	writeAPI(w, map[string]any{"estimates": res, "applied": in.Apply && err == nil}, err)
}

func (s *Server) apiManualPrice(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Asset string `json:"asset"`
		EUR   string `json:"eur"`
	}
	err := readJSON(w, r, &in)
	if err == nil {
		err = s.a.SetManualPrice(in.Asset, in.EUR)
	}
	writeAPI(w, map[string]bool{"saved": err == nil}, err)
}

func (s *Server) apiFileView(w http.ResponseWriter, r *http.Request) {
	v, err := s.a.OpenFile(r.URL.Query().Get("hash"))
	writeAPI(w, v, err)
}

func (s *Server) apiIncome(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Year int    `json:"year"`
		Pay  string `json:"pay"`
		Rate string `json:"rate"`
	}
	err := readJSON(w, r, &in)
	if err == nil {
		err = s.a.SetYearIncome(in.Year, in.Pay, in.Rate)
	}
	writeAPI(w, s.a.SettingsView(), err)
}

func (s *Server) apiRecords(w http.ResponseWriter, r *http.Request) {
	year := app.AllYears
	if r.URL.Query().Get("year") != "all" {
		year = s.year(r)
	}
	writeAPI(w, s.a.RecordsView(year, model.Kind(r.URL.Query().Get("kind"))), nil)
}

func (s *Server) apiQueueKind(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID   string `json:"id"`
		Kind string `json:"kind"`
	}
	err := readJSON(w, r, &in)
	if err == nil {
		err = s.a.QueueKind(in.ID, in.Kind)
	}
	writeAPI(w, map[string]int{"queued": len(s.a.S.Queue())}, err)
}

func (s *Server) apiReview(w http.ResponseWriter, r *http.Request) {
	writeAPI(w, s.a.ReviewView(s.year(r)), nil)
}

func (s *Server) apiReviewApply(w http.ResponseWriter, r *http.Request) {
	n, err := s.a.S.ApplyQueue()
	writeAPI(w, map[string]int{"applied": n}, err)
}

func (s *Server) apiReviewDiscard(w http.ResponseWriter, r *http.Request) {
	err := s.a.S.DiscardQueue()
	writeAPI(w, map[string]bool{"discarded": err == nil}, err)
}

// apiReviewDrop drops the queued change for one record.
func (s *Server) apiReviewDrop(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID string `json:"id"`
	}
	if err := readJSON(w, r, &in); err != nil {
		writeAPI(w, nil, err)
		return
	}
	err := s.a.Unqueue(in.ID)
	writeAPI(w, map[string]bool{"dropped": err == nil}, err)
}

// apiWhatIf works out the tax on a sale the person is considering. It
// changes nothing; it is a POST because it takes a form.
func (s *Server) apiWhatIf(w http.ResponseWriter, r *http.Request) {
	var in app.SaleForm
	if err := readJSON(w, r, &in); err != nil {
		writeAPI(w, nil, err)
		return
	}
	res, err := s.a.WhatIf(in)
	writeAPI(w, res, err)
}

// apiReviewSuggest shows what would be sent to the model (send false), or
// sends it and queues usable suggestions (send true); nothing is applied.
func (s *Server) apiReviewSuggest(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Year int  `json:"year"`
		Send bool `json:"send"`
	}
	if err := readJSON(w, r, &in); err != nil {
		writeAPI(w, nil, err)
		return
	}
	if in.Year == 0 {
		in.Year = s.a.Years()[0]
	}
	var run *app.KindRun
	var err error
	if in.Send {
		run, err = s.a.SendKindSuggestions(r.Context(), in.Year)
	} else {
		run, err = s.a.PrepareKindSuggestions(in.Year)
	}
	writeAPI(w, withError{run, errText(err)}, nil)
}

func (s *Server) apiDeadlines(w http.ResponseWriter, r *http.Request) {
	cal, err := s.a.Deadlines()
	writeAPI(w, cal, err)
}

func (s *Server) apiDocuments(w http.ResponseWriter, r *http.Request) {
	writeAPI(w, s.a.Documents(s.year(r)), nil)
}

func (s *Server) apiSheet(w http.ResponseWriter, r *http.Request) {
	sh, err := s.a.FilingSheet(s.year(r))
	writeAPI(w, sh, err)
}

func (s *Server) apiGlossary(w http.ResponseWriter, r *http.Request) {
	writeAPI(w, map[string]any{"terms": s.a.Glossary(r.URL.Query().Get("q"))}, nil)
}

func (s *Server) apiReliefs(w http.ResponseWriter, r *http.Request) {
	rv, err := s.a.Reliefs(s.year(r))
	writeAPI(w, rv, err)
}

// apiReliefsAdd stores a claim: the form as JSON in the "claim" field and
// any receipts as "receipts" files.
func (s *Server) apiReliefsAdd(w http.ResponseWriter, r *http.Request) {
	if err := parseMultipart(w, r); err != nil {
		writeAPI(w, nil, err)
		return
	}
	var f app.ReliefForm
	dec := json.NewDecoder(strings.NewReader(r.FormValue("claim")))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil {
		writeAPI(w, nil, fmt.Errorf("claim: %w", err))
		return
	}
	receipts := map[string][]byte{}
	for _, fh := range r.MultipartForm.File["receipts"] {
		name := filepath.Base(fh.Filename)
		if fh.Size > maxFileSize {
			writeAPI(w, nil, fmt.Errorf("%s: file too large (the limit is %d MB)", name, maxFileSize>>20))
			return
		}
		fr, err := fh.Open()
		if err != nil {
			writeAPI(w, nil, err)
			return
		}
		raw, err := io.ReadAll(io.LimitReader(fr, maxFileSize+1))
		fr.Close()
		if err != nil {
			writeAPI(w, nil, err)
			return
		}
		if _, dup := receipts[name]; dup {
			writeAPI(w, nil, fmt.Errorf("two receipts are named %s", name))
			return
		}
		receipts[name] = raw
	}
	v, err := s.a.AddRelief(f, receipts)
	writeAPI(w, v, err)
}

func (s *Server) apiChecksDone(w http.ResponseWriter, r *http.Request) {
	writeAPI(w, s.a.DoneFindings(s.year(r)), nil)
}

func (s *Server) apiChecksDoneSet(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Year int      `json:"year"`
		IDs  []string `json:"ids"`
		Done bool     `json:"done"`
	}
	if err := readJSON(w, r, &in); err != nil {
		writeAPI(w, nil, err)
		return
	}
	for _, id := range in.IDs {
		if err := s.a.SetFindingDone(in.Year, id, in.Done); err != nil {
			writeAPI(w, nil, err)
			return
		}
	}
	writeAPI(w, s.a.DoneFindings(in.Year), nil)
}

func (s *Server) apiChecks(w http.ResponseWriter, r *http.Request) {
	writeAPI(w, s.a.Checks(s.year(r)), nil)
}

func (s *Server) apiImportInfo(w http.ResponseWriter, r *http.Request) {
	writeAPI(w, map[string]any{"profiles": s.a.ProfileInfos(), "files": s.a.S.Files(), "model": s.a.ModelStatus()}, nil)
}

// apiImport imports every uploaded file and reports each one.
func (s *Server) apiImport(w http.ResponseWriter, r *http.Request) {
	if err := parseMultipart(w, r); err != nil {
		writeAPI(w, nil, err)
		return
	}
	results := []app.ImportResult{}
	for _, fh := range r.MultipartForm.File["files"] {
		name := filepath.Base(fh.Filename)
		if fh.Size > maxFileSize {
			results = append(results, app.ImportResult{File: name, Warnings: []string{}, Message: "file too large"})
			continue
		}
		f, err := fh.Open()
		if err != nil {
			results = append(results, app.ImportResult{File: name, Warnings: []string{}, Message: err.Error()})
			continue
		}
		raw, err := io.ReadAll(f)
		f.Close()
		if err != nil {
			results = append(results, app.ImportResult{File: name, Warnings: []string{}, Message: err.Error()})
			continue
		}
		results = append(results, s.a.ImportOne(name, raw, r.FormValue("profile")))
	}
	if len(results) == 0 {
		writeAPI(w, nil, fmt.Errorf("choose at least one file"))
		return
	}
	writeAPI(w, map[string]any{"results": results}, nil)
}

// apiScan shows what reading a scanned PDF would send (action "preview"),
// or reads it with the local model (action "send") and returns the checked
// rows as CSV text. Nothing is imported here.
func (s *Server) apiScan(w http.ResponseWriter, r *http.Request) {
	if err := parseMultipart(w, r); err != nil {
		writeAPI(w, nil, err)
		return
	}
	raw, name, err := readUpload(r, "pdf")
	if err == nil && raw == nil {
		err = fmt.Errorf("attach a scanned PDF statement")
	}
	if err != nil {
		writeAPI(w, nil, err)
		return
	}
	var e *app.Extraction
	if r.FormValue("action") == "send" {
		e, err = s.a.SendExtraction(r.Context(), name, raw, r.FormValue("pages"))
	} else {
		e, err = s.a.PrepareExtraction(name, raw, r.FormValue("pages"))
	}
	writeAPI(w, withError{e, errText(err)}, nil)
}

func (s *Server) apiScanRows(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
		CSV  string `json:"csv"`
	}
	if err := readJSON(w, r, &in); err != nil {
		writeAPI(w, nil, err)
		return
	}
	name := filepath.Base(in.Name)
	if name == "." || name == "/" || strings.TrimSpace(name) == "" {
		name = "statement.extracted.csv"
	}
	if strings.TrimSpace(in.CSV) == "" {
		writeAPI(w, nil, fmt.Errorf("no rows to import; read the PDF again"))
		return
	}
	writeAPI(w, s.a.ImportOne(name, []byte(in.CSV), "extracted"), nil)
}

func (s *Server) apiFormats(w http.ResponseWriter, r *http.Request) {
	writeAPI(w, map[string]any{"mappings": s.a.Mappings(), "model": s.a.ModelStatus()}, nil)
}

// formatsResult is a mapping test, save or model suggestion.
type formatsResult struct {
	Spec       string           `json:"spec"`
	SampleName string           `json:"sample_name"`
	Test       *app.MappingTest `json:"test,omitempty"`
	Suggestion *app.Suggestion  `json:"suggestion,omitempty"`
	Saved      bool             `json:"saved"`
	Error      string           `json:"error,omitempty"`
}

// apiFormatsPost tests or saves a mapping on an uploaded sample, or asks the
// model to propose one (action "preview" shows what would be sent).
func (s *Server) apiFormatsPost(w http.ResponseWriter, r *http.Request) {
	if err := parseMultipart(w, r); err != nil {
		writeAPI(w, nil, err)
		return
	}
	res := formatsResult{Spec: r.FormValue("spec")}
	raw, name, err := readUpload(r, "sample")
	if err == nil && raw == nil {
		err = fmt.Errorf("attach a sample file from the bank to test the format on")
	}
	if err != nil {
		writeAPI(w, nil, err)
		return
	}
	res.SampleName = name
	switch action := r.FormValue("action"); action {
	case "preview":
		res.Suggestion, err = s.a.PrepareSuggestion(name, raw)
	case "suggest":
		res.Suggestion, err = s.a.SendSuggestion(r.Context(), name, raw)
		if res.Suggestion != nil && res.Suggestion.Spec != "" {
			res.Spec, res.Test = res.Suggestion.Spec, res.Suggestion.Test
		}
	case "test", "save":
		if strings.TrimSpace(res.Spec) == "" {
			err = fmt.Errorf("paste or write a mapping first, or ask your model to suggest one")
			break
		}
		if action == "save" {
			res.Test, err = s.a.SaveMapping([]byte(res.Spec), name, raw)
			res.Saved = err == nil
		} else {
			res.Test, err = s.a.TestMapping([]byte(res.Spec), name, raw)
		}
	default:
		err = fmt.Errorf("unknown action %q", action)
	}
	res.Error = errText(err)
	writeAPI(w, res, nil)
}

func (s *Server) apiFormatsRemove(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
	}
	err := readJSON(w, r, &in)
	if err == nil {
		err = s.a.RemoveMapping(in.Name)
	}
	writeAPI(w, map[string]bool{"removed": err == nil}, err)
}

func (s *Server) apiSettings(w http.ResponseWriter, r *http.Request) {
	writeAPI(w, s.a.SettingsView(), nil)
}

func (s *Server) apiSettingsPost(w http.ResponseWriter, r *http.Request) {
	var f app.SettingsForm
	err := readJSON(w, r, &f)
	if err == nil {
		err = s.a.SaveSettings(f)
	}
	writeAPI(w, s.a.SettingsView(), err)
}

func (s *Server) apiSettingsModel(w http.ResponseWriter, r *http.Request) {
	var m model.ModelSettings
	err := readJSON(w, r, &m)
	if err == nil {
		err = s.a.SetModel(m)
	}
	writeAPI(w, s.a.ModelStatus(), err)
}

// apiSettingsFX uses an uploaded rates file, or, with none, fetches the
// ECB's (the person pressed the button: AGENTS.md #8).
func (s *Server) apiSettingsFX(w http.ResponseWriter, r *http.Request) {
	if err := parseMultipart(w, r); err != nil {
		writeAPI(w, nil, err)
		return
	}
	raw, name, err := readUpload(r, "rates")
	var st app.FXStatus
	switch {
	case err != nil:
	case raw != nil:
		st, err = s.a.ImportFX(name, raw)
	default:
		st, err = s.a.UpdateFX(r.Context())
	}
	writeAPI(w, st, err)
}

func (s *Server) apiValues(w http.ResponseWriter, r *http.Request) {
	writeAPI(w, map[string]any{"values": s.a.Values()}, nil)
}

func (s *Server) apiValuesPrice(w http.ResponseWriter, r *http.Request) {
	var p model.Price
	var v app.Value
	err := readJSON(w, r, &p)
	if err == nil {
		v, err = s.a.AddPrice(p)
	}
	writeAPI(w, v, err)
}

func (s *Server) apiValuesReorg(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Date          string `json:"date"`
		From          string `json:"from"`
		To            string `json:"to"`
		Qty           string `json:"qty"`
		NewValue      string `json:"new_value"`
		RetainedValue string `json:"retained_value"`
		Cash          string `json:"cash"`
		Note          string `json:"note"`
	}
	var v app.Value
	err := readJSON(w, r, &in)
	if err == nil {
		v, err = s.a.AddReorgForm(in.Date, in.From, in.To, in.Qty, in.NewValue, in.RetainedValue, in.Cash, in.Note)
	}
	writeAPI(w, v, err)
}

func (s *Server) apiValuesSavings(w http.ResponseWriter, r *http.Request) {
	var f app.SavingsForm
	var v app.Value
	err := readJSON(w, r, &f)
	if err == nil {
		v, err = s.a.AddSavings(f)
	}
	writeAPI(w, v, err)
}

func (s *Server) apiValuesRates(w http.ResponseWriter, r *http.Request) {
	var f app.RatesForm
	var v app.Value
	err := readJSON(w, r, &f)
	if err == nil {
		v, err = s.a.AddRates(f)
	}
	writeAPI(w, v, err)
}

func (s *Server) apiValuesRemove(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID string `json:"id"`
	}
	err := readJSON(w, r, &in)
	if err == nil {
		err = s.a.RemoveValue(in.ID)
	}
	writeAPI(w, map[string]bool{"removed": err == nil}, err)
}

// apiAsk answers a question about a year's figures, or returns what would be
// sent for the person to confirm first. It changes nothing.
func (s *Server) apiAsk(w http.ResponseWriter, r *http.Request) {
	var in app.AskInput
	if err := readJSON(w, r, &in); err != nil {
		writeAPI(w, nil, err)
		return
	}
	res, err := s.a.Ask(r.Context(), in)
	writeAPI(w, res, err)
}

// apiAskStream is apiAsk as newline-delimited JSON: one line for each tool
// call as it starts and finishes, then a "done" line with the result or an
// "error" line. Closing the request stops the model call.
func (s *Server) apiAskStream(w http.ResponseWriter, r *http.Request) {
	var in app.AskInput
	if err := readJSON(w, r, &in); err != nil {
		writeAPI(w, nil, err)
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-store")
	enc := json.NewEncoder(w)
	rc := http.NewResponseController(w)
	send := func(v any) {
		enc.Encode(v)
		rc.Flush()
	}
	in.OnEvent = func(e app.AskEvent) { send(e) }
	res, err := s.a.Ask(r.Context(), in)
	if err != nil {
		send(map[string]string{"type": "error", "error": err.Error()})
		return
	}
	send(map[string]any{"type": "done", "result": res})
}

// apiQuery runs a read-only query over the person's payments and trades.
func (s *Server) apiQuery(w http.ResponseWriter, r *http.Request) {
	var in struct {
		SQL string `json:"sql"`
	}
	if err := readJSON(w, r, &in); err != nil {
		writeAPI(w, nil, err)
		return
	}
	res, err := s.a.Query(r.Context(), in.SQL)
	writeAPI(w, res, err)
}

// apiAskFigures lists a year's figures, for choosing what to ask about.
func (s *Server) apiAskFigures(w http.ResponseWriter, r *http.Request) {
	type figure struct {
		ID     string `json:"id"`
		Label  string `json:"label"`
		Amount string `json:"amount"`
	}
	year, _ := strconv.Atoi(r.URL.Query().Get("year"))
	res, err := s.a.Report(year)
	if err != nil {
		writeAPI(w, nil, err)
		return
	}
	out := []figure{}
	for _, f := range res.Figures {
		out = append(out, figure{f.ID, f.Label, f.Amount.String()})
	}
	writeAPI(w, out, nil)
}
