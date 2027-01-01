// Package demo is the invented person behind taxfold's browser demo: a PAYE
// employee's 2026 as it stood on 1 December 2026. It holds no tax logic. It
// imports synthetic files through the same app and web packages the CLI and
// `taxfold serve` use, and keeps out of the way of anything a browser tab
// cannot do. Nothing here is built into the normal binary.
package demo

import (
	"embed"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/CathalByrneGit/taxfold/internal/app"
	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/web"
)

//go:embed files/*.csv
var files embed.FS

// Today is the demo's fixed date: noon UTC on 1 December 2026. With a live
// clock the demo would slowly fill with overdue dates; on 1 December the
// first CGT payment is still two weeks away.
var Today = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

// File returns one of the demo's embedded files (the sample a visitor can
// import, for example).
func File(name string) ([]byte, error) { return files.ReadFile("files/" + name) }

// imported are the files the invented person "already imported", in order.
// sample-bunq.csv is not here: it is for visitors to try.
var imported = []string{"aib.csv", "raisin.csv", "broker.csv", "trades.csv"}

// offline is the HTTP transport of a demo that has no network.
type offline struct{}

func (offline) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New(Unavailable)
}

// New opens a profile in dir, imports the invented person's files and
// returns the demo's handler. It sends the session cookie itself.
func New(dir string) (http.Handler, error) {
	a, err := app.Open(dir)
	if err != nil {
		return nil, fmt.Errorf("demo: %w", err)
	}
	a.Now = func() time.Time { return Today }
	a.HTTP = &http.Client{Transport: offline{}}
	for _, name := range imported {
		raw, err := files.ReadFile("files/" + name)
		if err != nil {
			return nil, err
		}
		if r := a.ImportOne(name, raw, ""); !r.OK {
			return nil, fmt.Errorf("demo: import %s: %s", name, r.Message)
		}
	}
	err = a.SaveSettings(app.SettingsForm{
		PAYE:        true,
		Marginal:    "40",
		PAYEIncome:  "45000",
		DIRT:        map[string]string{"AIB": "yes", "Raisin": "no"},
		Withholding: map[string]string{"Other": "none"},
	})
	if err != nil {
		return nil, fmt.Errorf("demo: settings: %w", err)
	}
	// One change waits in Review, so the page is not empty. It is left unapplied.
	var queued bool
	for _, r := range a.S.Records() {
		if r.Kind == model.KindUnknown && strings.Contains(r.Description, "E PERSON") {
			if err := a.QueueKind(r.ID, string(model.KindTransfer)); err != nil {
				return nil, fmt.Errorf("demo: queue: %w", err)
			}
			queued = true
		}
	}
	if !queued {
		return nil, errors.New("demo: the unclassified payment is missing")
	}
	s, err := web.New(a)
	if err != nil {
		return nil, err
	}
	inner := s.Handler()
	return Block(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The server's own checks stay as they are; the demo meets them.
		r.Host = "127.0.0.1"
		r.AddCookie(&http.Cookie{Name: "taxfold_session", Value: s.Token()})
		inner.ServeHTTP(w, r)
	})), nil
}
