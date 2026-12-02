package app

import (
	"encoding/json"
	"fmt"
	"math/big"
	"strings"
	"time"

	"github.com/CathalByrneGit/taxfold/internal/ingest"
	"github.com/CathalByrneGit/taxfold/internal/model"
	"github.com/CathalByrneGit/taxfold/internal/money"
)

// ValueSavings is a savings account the person describes by hand, for
// banks that give no export (e.g. Raisin's partner banks). taxfold works out
// the interest it pays from the amount, rate and dates, as an estimate.
const ValueSavings = "savings"

// Savings is a deposit the person entered.
type Savings struct {
	ID          string       `json:"id,omitempty"`
	Institution string       `json:"institution"` // e.g. "Raisin (Example Bank AG)"
	Name        string       `json:"name"`        // e.g. "12-month fixed term"
	Opened      string       `json:"opened"`      // YYYY-MM-DD
	Amount      money.Amount `json:"amount"`      // euro deposited
	Rate        string       `json:"rate"`        // yearly rate in percent, e.g. "2.75"
	Matures     string       `json:"matures,omitempty"`
	Closed      string       `json:"closed,omitempty"` // for an easy-access account closed early
	Pays        string       `json:"pays"`             // "maturity", "annually", "quarterly" or "monthly"
	Note        string       `json:"note,omitempty"`
}

var paysMonths = map[string]int{"annually": 12, "quarterly": 3, "monthly": 1, "maturity": 0}

// SavingsForm is a savings account as typed (text fields).
type SavingsForm struct {
	Institution string `json:"institution"`
	Name        string `json:"name"`
	Opened      string `json:"opened"`
	Amount      string `json:"amount"`
	Rate        string `json:"rate"`
	Matures     string `json:"matures"`
	Closed      string `json:"closed"`
	Pays        string `json:"pays"`
	Note        string `json:"note"`
}

// AddSavings checks and stores a savings account.
func (a *App) AddSavings(f SavingsForm) (Value, error) {
	s := Savings{Institution: strings.TrimSpace(f.Institution), Name: strings.TrimSpace(f.Name), Opened: strings.TrimSpace(f.Opened),
		Matures: strings.TrimSpace(f.Matures), Closed: strings.TrimSpace(f.Closed), Pays: strings.ToLower(strings.TrimSpace(f.Pays)),
		Rate: strings.TrimSuffix(strings.TrimSpace(f.Rate), "%"), Note: strings.TrimSpace(f.Note)}
	if s.Institution == "" {
		return Value{}, fmt.Errorf("give the bank, e.g. Raisin (Example Bank AG)")
	}
	if s.Name == "" {
		s.Name = "Savings"
	}
	if err := validDate(s.Opened); err != nil {
		return Value{}, fmt.Errorf("opened: %w", err)
	}
	for _, d := range []struct{ name, v string }{{"matures", s.Matures}, {"closed", s.Closed}} {
		if d.v == "" {
			continue
		}
		if err := validDate(d.v); err != nil {
			return Value{}, fmt.Errorf("%s: %w", d.name, err)
		}
		if d.v <= s.Opened {
			return Value{}, fmt.Errorf("%s (%s) must be after the account opened (%s)", d.name, d.v, s.Opened)
		}
	}
	amt, err := ingest.ParseAmount(f.Amount, "EUR")
	if err != nil || amt.Minor <= 0 {
		return Value{}, fmt.Errorf("amount %q: give the euro deposited, e.g. 10000", f.Amount)
	}
	s.Amount = amt
	if !positiveDecimal(s.Rate) {
		return Value{}, fmt.Errorf("rate %q: give the yearly rate in percent, e.g. 2.75", f.Rate)
	}
	if s.Pays == "" {
		s.Pays = "maturity"
	}
	if _, ok := paysMonths[s.Pays]; !ok {
		return Value{}, fmt.Errorf("interest paid %q: maturity, annually, quarterly or monthly", f.Pays)
	}
	if s.Pays == "maturity" && s.Matures == "" && s.Closed == "" {
		return Value{}, fmt.Errorf("interest paid at maturity needs the maturity date")
	}
	return a.addValue(ValueSavings, s)
}

func (a *App) activeSavings() []Savings {
	var out []Savings
	for _, in := range a.S.Inputs() {
		if in.Kind != ValueSavings || in.RemovedAt != "" {
			continue
		}
		var s Savings
		if json.Unmarshal(in.Body, &s) == nil {
			s.ID = in.ID
			out = append(out, s)
		}
	}
	return out
}

func savingsSummary(s Savings) string {
	t := fmt.Sprintf("%s %s: %s at %s%% from %s", s.Institution, s.Name, s.Amount, s.Rate, s.Opened)
	if s.Matures != "" {
		t += " to " + s.Matures
	}
	t += ", interest paid " + map[string]string{"maturity": "at maturity", "annually": "yearly", "quarterly": "quarterly", "monthly": "monthly"}[s.Pays]
	if s.Closed != "" {
		t += ", closed " + s.Closed
	}
	return t
}

// SavingsInterest works out the interest payments a savings account made
// up to asOf: simple interest on the amount (paid out, not added to it), at
// the yearly rate, actual days over 365, each payment rounded to the cent.
func SavingsInterest(s Savings, asOf string) []model.Record {
	end := s.Matures
	if s.Closed != "" && (end == "" || s.Closed < end) {
		end = s.Closed
	}
	var dates []string // payment dates
	if m := paysMonths[s.Pays]; m > 0 {
		open, _ := time.Parse(model.DateLayout, s.Opened)
		for i := 1; ; i++ {
			d := open.AddDate(0, m*i, 0).Format(model.DateLayout)
			if (end != "" && d >= end) || d > asOf {
				break
			}
			dates = append(dates, d)
		}
	}
	if end != "" && end <= asOf {
		dates = append(dates, end) // the last (or only) payment, at maturity or closing
	}
	rate, _ := new(big.Rat).SetString(s.Rate)
	var out []model.Record
	from := s.Opened
	for i, d := range dates {
		f, _ := time.Parse(model.DateLayout, from)
		t, _ := time.Parse(model.DateLayout, d)
		days := int64(t.Sub(f).Hours() / 24)
		// cents = amount x rate/100 x days/365, half away from zero
		q := new(big.Rat).Mul(new(big.Rat).SetInt64(s.Amount.Minor), rate)
		q.Mul(q, big.NewRat(days, 36500))
		num, den := q.Num(), q.Denom()
		n := new(big.Int).Add(new(big.Int).Mul(num, big.NewInt(2)), den)
		n.Quo(n, new(big.Int).Mul(den, big.NewInt(2)))
		out = append(out, model.Record{
			ID: fmt.Sprintf("%s-i%d", s.ID, i+1), FileHash: "", Row: i + 1, Profile: "entered", Institution: s.Institution, Account: s.Name,
			Date: d, Amount: money.New(n.Int64(), "EUR"), Withheld: money.New(0, "EUR"), Kind: model.KindInterest, KindBy: "value:" + s.ID,
			Description: fmt.Sprintf("Interest %s to %s, estimated from your entry %s (%s%% on %s)", from, d, s.ID, s.Rate, s.Amount), Version: 1,
		})
		from = d
	}
	return out
}

// records is every record: the imported ones and the interest worked out
// from savings accounts the person entered.
func (a *App) records() []model.Record {
	recs := a.S.Records()
	asOf := a.now().Format(model.DateLayout)
	for _, s := range a.activeSavings() {
		recs = append(recs, SavingsInterest(s, asOf)...)
	}
	return recs
}
