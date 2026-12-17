package app

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/CathalByrneGit/taxfold/internal/juris/ie"
	"github.com/CathalByrneGit/taxfold/internal/money"
	"github.com/CathalByrneGit/taxfold/internal/store"
)

// ValueRelief is a claim for a PAYE credit or relief the person entered:
// health expenses, rent, remote working, tuition fees, flat-rate expenses
// or pension contributions, with its receipts kept by SHA-256.
const ValueRelief = "relief"

// maxReceipt bounds one receipt file.
const maxReceipt = 20 << 20

// ReliefForm is a claim as typed. Amounts are euro text.
type ReliefForm struct {
	Year        int    `json:"year"`
	Kind        string `json:"kind"`
	Description string `json:"description"` // e.g. "GP visits", "MSc fees, 2026/27"
	Amount      string `json:"amount"`
	Refund      string `json:"refund,omitempty"`    // health: paid back by insurance or the HSE
	Dental      bool   `json:"dental,omitempty"`    // health: non-routine dental (Med 2)
	Joint       bool   `json:"joint,omitempty"`     // rent: jointly assessed couple
	HeatElec    string `json:"heat_elec,omitempty"` // remote: the year's heat and electricity bills
	Broadband   string `json:"broadband,omitempty"` // remote: the year's broadband bills
	Days        int    `json:"days,omitempty"`      // remote: days worked from home
	Allowance   string `json:"allowance,omitempty"` // remote: paid by the employer tax-free
	PartTime    bool   `json:"part_time,omitempty"` // tuition
	Age         int    `json:"age,omitempty"`       // pension: at 31 December
	Earnings    string `json:"earnings,omitempty"`  // pension: net relevant earnings
}

// Relief is a stored claim, with its receipts.
type Relief struct {
	ID string `json:"id,omitempty"`
	ReliefForm
	Receipts []Receipt `json:"receipts"`
}

// Receipt is a file kept as evidence for a claim, stored by its SHA-256.
type Receipt struct {
	Name   string `json:"name"`
	SHA256 string `json:"sha256"`
	Bytes  int    `json:"bytes"`
}

var reliefKinds = map[string]string{
	ie.ReliefHealth: "health expenses", ie.ReliefRent: "rent", ie.ReliefRemote: "remote working",
	ie.ReliefTuition: "tuition fees", ie.ReliefFlatRate: "flat-rate expenses", ie.ReliefPension: "pension contributions",
}

// ReliefKinds lists the kinds of claim, sorted.
func ReliefKinds() []string {
	out := make([]string, 0, len(reliefKinds))
	for k := range reliefKinds {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// AddRelief checks and stores a claim with its receipts (name to content).
func (a *App) AddRelief(f ReliefForm, receipts map[string][]byte) (Value, error) {
	f.Kind = strings.TrimSpace(f.Kind)
	f.Description = strings.TrimSpace(f.Description)
	if _, ok := reliefKinds[f.Kind]; !ok {
		return Value{}, fmt.Errorf("relief: kind %q: want one of %s", f.Kind, strings.Join(ReliefKinds(), ", "))
	}
	if f.Year < 2000 || f.Year > a.now().Year()+1 {
		return Value{}, fmt.Errorf("relief: year %d is not a tax year taxfold can use", f.Year)
	}
	if _, err := reliefEntry(Relief{ReliefForm: f}); err != nil {
		return Value{}, err
	}
	r := Relief{ReliefForm: f, Receipts: []Receipt{}}
	names := make([]string, 0, len(receipts))
	for n := range receipts {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		raw := receipts[n]
		if len(raw) == 0 || len(raw) > maxReceipt {
			return Value{}, fmt.Errorf("relief: receipt %s must be between 1 byte and %d MB", n, maxReceipt>>20)
		}
		sum := sha256.Sum256(raw)
		h := hex.EncodeToString(sum[:])
		if err := store.WriteBlob(a.Dir, h, raw); err != nil {
			return Value{}, fmt.Errorf("relief: keep receipt %s: %w", n, err)
		}
		r.Receipts = append(r.Receipts, Receipt{Name: filepath.Base(n), SHA256: h, Bytes: len(raw)})
	}
	return a.addValue(ValueRelief, r)
}

func (a *App) activeReliefs() []Relief {
	var out []Relief
	for _, in := range a.S.Inputs() {
		if in.Kind != ValueRelief || in.RemovedAt != "" {
			continue
		}
		var r Relief
		if json.Unmarshal(in.Body, &r) == nil {
			r.ID = in.ID
			out = append(out, r)
		}
	}
	return out
}

// reliefEntry turns a stored claim into the computation's entry.
func reliefEntry(r Relief) (ie.ReliefEntry, error) {
	e := ie.ReliefEntry{ID: r.ID, Kind: r.Kind, Dental: r.Dental, Joint: r.Joint, Days: r.Days, PartTime: r.PartTime, Age: r.Age}
	euro := func(name, s string, required bool) (int64, error) {
		s = strings.TrimSpace(s)
		if s == "" {
			if required {
				return 0, fmt.Errorf("relief: %s is required for %s", name, reliefKinds[r.Kind])
			}
			return 0, nil
		}
		m, err := money.Parse(s, "EUR")
		if err != nil || m.Minor < 0 {
			return 0, fmt.Errorf("relief: %s %q: want an amount in euro", name, s)
		}
		return m.Minor, nil
	}
	var err error
	if r.Kind == ie.ReliefRemote {
		if e.HeatElec, err = euro("heat and electricity", r.HeatElec, false); err != nil {
			return e, err
		}
		if e.Broadband, err = euro("broadband", r.Broadband, false); err != nil {
			return e, err
		}
		if e.Allowance, err = euro("employer allowance", r.Allowance, false); err != nil {
			return e, err
		}
		if e.HeatElec+e.Broadband == 0 || r.Days <= 0 || r.Days > 366 {
			return e, fmt.Errorf("relief: remote working needs the year's bills and the days worked from home (1 to 366)")
		}
		return e, nil
	}
	if e.Amount, err = euro("amount", r.Amount, true); err != nil {
		return e, err
	}
	if e.Refund, err = euro("refund", r.Refund, false); err != nil {
		return e, err
	}
	if r.Kind == ie.ReliefPension {
		if e.Earnings, err = euro("earnings", r.Earnings, false); err != nil {
			return e, err
		}
		if r.Age < 0 || r.Age > 120 {
			return e, fmt.Errorf("relief: age %d", r.Age)
		}
	}
	return e, nil
}

// ReliefsView is a year's claims and what they are worth.
type ReliefsView struct {
	*ie.Reliefs
	Claims []Relief `json:"claims"`
	Kinds  []string `json:"kinds"`
	Years  []int    `json:"years"` // years still open under the four-year rule
}

// Reliefs works out a year's credits and reliefs from the claims entered.
func (a *App) Reliefs(year int) (*ReliefsView, error) {
	claims := []Relief{}
	var entries []ie.ReliefEntry
	for _, r := range a.activeReliefs() {
		if r.Year != year {
			continue
		}
		e, err := reliefEntry(r)
		if err != nil {
			return nil, err
		}
		claims = append(claims, r)
		entries = append(entries, e)
	}
	set, today := a.S.Settings().ForYear(year), a.now().Format("2006-01-02")
	var res *ie.Reliefs
	var err error
	if set.RateBand != "" {
		res, err = ie.ComputeReliefsBand(year, entries, set.RateBand, set.PAYEIncomeCents, today)
	} else {
		res, err = ie.ComputeReliefs(year, entries, set.MarginalRateBps, today)
	}
	if err != nil {
		return nil, err
	}
	v := &ReliefsView{Reliefs: res, Claims: claims, Kinds: ReliefKinds(), Years: []int{}}
	now := a.now().Year()
	for y := now; y >= now-4; y-- {
		v.Years = append(v.Years, y)
	}
	return v, nil
}

// receiptFiles lists every receipt of every claim still in use, for the
// evidence pack: hash to file name.
func (a *App) receiptFiles(year int) map[string]string {
	out := map[string]string{}
	for _, r := range a.activeReliefs() {
		if r.Year == year {
			for _, rc := range r.Receipts {
				out[rc.SHA256] = rc.Name
			}
		}
	}
	return out
}

func reliefSummary(r Relief) string {
	amt := r.Amount
	if r.Kind == ie.ReliefRemote {
		amt = fmt.Sprintf("bills %s + %s, %d days", orZero(r.HeatElec), orZero(r.Broadband), r.Days)
	}
	s := fmt.Sprintf("%d %s: %s", r.Year, reliefKinds[r.Kind], amt)
	if r.Description != "" {
		s += " (" + r.Description + ")"
	}
	if n := len(r.Receipts); n > 0 {
		s += ", " + strconv.Itoa(n) + " receipt(s)"
	}
	return s
}

func orZero(s string) string {
	if strings.TrimSpace(s) == "" {
		return "0"
	}
	return s
}

// readReceipt reads a kept receipt; for the evidence pack.
func (a *App) readReceipt(hash string) ([]byte, error) {
	return os.ReadFile(filepath.Join(store.BlobDir(a.Dir), hash))
}
