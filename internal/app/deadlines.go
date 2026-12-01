package app

import (
	"fmt"
	"io"
	"sort"
	"time"

	"github.com/CathalByrneGit/taxfold/internal/juris/ie"
	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/report"
)

// Deadline is one dated thing to do: file, pay, or value fund units.
type Deadline struct {
	Date    string `json:"date"` // model.DateLayout
	TaxYear int    `json:"tax_year"`
	Kind    string `json:"kind"` // "task" (from a year's checklist) or "deemed_disposal"
	ID      string `json:"id"`   // task ID, or deemed.<trade ID>
	Title   string `json:"title"`
	Detail  string `json:"detail"`
	Source  string `json:"source,omitempty"`
	Past    bool   `json:"past"`
}

// Calendar is every deadline taxfold knows of, oldest first.
type Calendar struct {
	AsOf      string     `json:"as_of"`
	Deadlines []Deadline `json:"deadlines"`
	Notice    string     `json:"notice"`
}

// Deadlines collects the dated tasks from each supported tax year that has
// data, plus the next 8-year deemed disposal of fund units still held that
// falls after the last of those years.
func (a *App) Deadlines() (*Calendar, error) {
	today := a.now().Format(model.DateLayout)
	cal := &Calendar{AsOf: today, Deadlines: []Deadline{}, Notice: ie.Notice}
	years := a.Years()
	last := 0
	for _, y := range years {
		last = max(last, y)
		res, err := a.Report(y)
		if err != nil {
			return nil, fmt.Errorf("deadlines %d: %w", y, err)
		}
		for _, t := range res.Tasks {
			if t.Due == "" {
				continue
			}
			cal.Deadlines = append(cal.Deadlines, Deadline{Date: t.Due, TaxYear: y, Kind: "task", ID: t.ID,
				Title: t.Title, Detail: t.Detail, Source: t.Source})
		}
	}
	for _, d := range ie.UpcomingDeemedDisposals(a.S.Trades(), last) {
		y, _ := time.Parse(model.DateLayout, d.Date)
		cal.Deadlines = append(cal.Deadlines, Deadline{Date: d.Date, TaxYear: y.Year(), Kind: "deemed_disposal", ID: "deemed." + d.TradeID,
			Title: fmt.Sprintf("8-year deemed disposal of %s bought %s", d.Asset, d.Bought),
			Detail: fmt.Sprintf("Units still held (cost %s) are treated as sold on this date and taxed at the exit-tax rate for %d. "+
				"taxfold does not yet have rules for that year, so the filing deadline is not shown.", d.Cost, y.Year())})
	}
	sort.SliceStable(cal.Deadlines, func(i, j int) bool {
		if cal.Deadlines[i].Date != cal.Deadlines[j].Date {
			return cal.Deadlines[i].Date < cal.Deadlines[j].Date
		}
		return cal.Deadlines[i].ID < cal.Deadlines[j].ID
	})
	for i := range cal.Deadlines {
		cal.Deadlines[i].Past = cal.Deadlines[i].Date < today
	}
	return cal, nil
}

// ICS writes the calendar as an iCalendar file of all-day events.
func (c *Calendar) ICS(w io.Writer, stamp time.Time) error {
	evs := make([]report.Event, 0, len(c.Deadlines))
	for _, d := range c.Deadlines {
		desc := d.Detail
		if d.Source != "" {
			desc += "\nSource: " + d.Source
		}
		desc += "\n" + c.Notice
		evs = append(evs, report.Event{
			UID:     fmt.Sprintf("%s.%d@taxfold", d.ID, d.TaxYear),
			Date:    d.Date,
			Summary: d.Title,
			Detail:  desc,
		})
	}
	return report.ICS(w, "taxfold deadlines", evs, stamp)
}
