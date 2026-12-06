package ie

import (
	"strings"
	"testing"

	"github.com/CathalByrneGit/taxfold/internal/model"
)

// A PAYE employee in 2026 (Form 12): Irish interest with DIRT (€67 credited,
// €100 gross at 33%), €50 of interest without DIRT, an Irish dividend (€75
// net of 25% DWT, €100 gross), a US dividend (€85 net of the 15% treaty rate,
// €100 gross), and two sales of GAIN bought for €1,000: a €2,000 gain in May
// and a €500 gain in December. Net €2,500 less the €1,270 exemption: €1,230
// charged, €730 of it arising by 30 November (€2,000 - €1,270) and €500 in December.
func TestFilingSheetForm12(t *testing.T) {
	set := model.DefaultSettings()
	set.DIRTAtSource["Revolut"] = model.No
	set.DividendWithholding = map[string]string{"Example Broker": "US"}
	recs := []model.Record{
		rec("r1", "AIB", "2026-03-01", 6700, model.KindInterest),
		rec("r2", "Revolut", "2026-04-01", 5000, model.KindInterest),
		rec("r3", "AIB", "2026-05-01", 7500, model.KindDividendIrish),
		rec("r4", "Example Broker", "2026-06-01", 8500, model.KindDividendForeign),
	}
	trades := []model.Trade{
		trade("b1", "2025-01-10", "GAIN", model.Buy, 10*model.QtyScale, 100000),
		trade("s1", "2026-05-01", "GAIN", model.Sell, 5*model.QtyScale, 250000),
		trade("s2", "2026-12-05", "GAIN", model.Sell, 5*model.QtyScale, 100000),
	}
	res, err := Compute(2026, recs, trades, set)
	if err != nil {
		t.Fatal(err)
	}
	sh, err := FilingSheet(res, recs, trades, set)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(sh.Forms, ",") != "Form 12,CG1" || sh.FormYear != 2025 || len(sh.Notes) == 0 {
		t.Fatalf("forms %v, form year %d", sh.Forms, sh.FormYear)
	}
	type want struct {
		form, line, text string
		amount           int64
		status           string
	}
	for _, w := range []want{
		{"Form 12", "Panel 23", "DIRT was deducted", 10000, "enter"},
		{"Form 12", "Panel 23, 39 or 40(a)", "Revolut", 5000, "check"},
		{"Form 12", "Panel 25(a)(i)", "Irish resident", 10000, "enter"},
		{"Form 12", "Panel 31", "US dividends", 10000, "enter"},
		{"Form 12", "Panel 82", "Chargeable gains", 250000, "enter"},
		{"Form 12", "Panel 82", "Personal exemption", 127000, "enter"},
		{"Form 12", "Panel 82", "Net chargeable gain", 123000, "enter"},
		{"Form 12", "Panel 82", "1 January to 30 November", 73000, "enter"},
		{"Form 12", "Panel 82", "in December", 50000, "enter"},
		{"CG1", "1(a)", "quoted", 350000, "check"},
		{"CG1", "10", "Chargeable gains", 250000, "enter"},
		{"CG1", "19", "Net chargeable gain", 123000, "enter"},
		{"CG1", "24(a)", "30 November", 73000, "enter"},
		{"CG1", "25(a)", "December", 50000, "enter"},
	} {
		found := false
		for _, l := range sh.Lines {
			if l.Form == w.form && l.Line == w.line && strings.Contains(l.Text, w.text) {
				found = true
				if l.Amount == nil || l.Amount.Minor != w.amount || l.Status != w.status || l.Source == "" {
					t.Errorf("%s %s %q: amount %v status %q", w.form, w.line, w.text, l.Amount, l.Status)
				}
				if l.Status == "check" && len(l.Options) == 0 && l.Note == "" {
					t.Errorf("%s %s: a check line must say what to check", w.form, w.line)
				}
			}
		}
		if !found {
			t.Errorf("missing %s %s %q", w.form, w.line, w.text)
		}
	}
	for _, l := range sh.Lines {
		if l.Form == "CG1" && l.Line == "1(a)" && l.Count != 2 {
			t.Errorf("disposals counted %d, want 2", l.Count)
		}
	}
}

// Form 11 uses its own line numbers, and a loss year carries losses forward:
// €300 of this year's loss and the €200 carried in stay unused.
func TestFilingSheetForm11Losses(t *testing.T) {
	set := model.DefaultSettings()
	set.PAYE = false
	trades := []model.Trade{
		trade("b1", "2024-01-10", "LOSS", model.Buy, model.QtyScale, 50000),
		trade("s1", "2025-03-01", "LOSS", model.Sell, model.QtyScale, 30000), // 2025: €200 loss carried in
		trade("b2", "2025-06-01", "LOSS2", model.Buy, model.QtyScale, 40000),
		trade("s2", "2026-03-01", "LOSS2", model.Sell, model.QtyScale, 10000), // 2026: €300 loss
	}
	res, err := Compute(2026, nil, trades, set)
	if err != nil {
		t.Fatal(err)
	}
	res.Tasks = append(res.Tasks, Task{ID: "file.form11"})
	sh, err := FilingSheet(res, nil, trades, set)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(sh.Forms, ",") != "Form 11" {
		t.Fatalf("forms %v", sh.Forms)
	}
	got := map[string]int64{}
	for _, l := range sh.Lines {
		if l.Amount != nil {
			got[l.Line] = l.Amount.Minor
		}
	}
	for line, w := range map[string]int64{"810": 0, "811": 30000, "817": 0, "818": 0, "819": 0, "821": 30000, "822": 20000} {
		if got[line] != w {
			t.Errorf("line %s = %d, want %d", line, got[line], w)
		}
	}
	if _, ok := got["824(a)"]; ok {
		t.Error("no charge lines in a loss year")
	}
}
