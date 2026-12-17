package ie

import (
	"fmt"
	"time"

	"github.com/CathalByrneGit/taxfold/internal/money"
)

// ReliefRules are one year's rates and limits for the credits and reliefs
// taxfold works out from amounts the person enters.
type ReliefRules struct {
	StandardRate    Value // the rate health expenses, rent and tuition are relieved at
	RentCreditMax   Value
	RentCreditJoint Value // for a jointly assessed couple
	RemoteShare     Value // share of heat, electricity and broadband attributed to remote working
	TuitionMax      Value // per course, per person, per academic year
	TuitionFullTime Value // disregard, once per claim
	TuitionPartTime Value
	PensionCap      Value // the most earnings counted for pension relief
	PensionBands    []PensionBand
}

// PensionBand is the share of earnings that pension contributions are
// relieved up to, below an age (the last band has no age limit).
type PensionBand struct {
	UnderAge int // 0 for the last band
	Rate     Value
}

func (r ReliefRules) all() []Value {
	if r.StandardRate.ID == "" {
		return nil
	}
	vs := []Value{r.StandardRate, r.RentCreditMax, r.RentCreditJoint, r.RemoteShare, r.TuitionMax, r.TuitionFullTime, r.TuitionPartTime, r.PensionCap}
	for _, b := range r.PensionBands {
		vs = append(vs, b.Rate)
	}
	return vs
}

func reliefs2026() ReliefRules {
	band := func(under int, bps int64, label string) PensionBand {
		return PensionBand{under, Value{fmt.Sprintf("ie.pension.band.%d.2026", bps/100), "Pension contributions relieved up to this share of earnings: " + label, bps, "bps", srcPensionLimits}}
	}
	return ReliefRules{
		StandardRate:    Value{"ie.relief.standard.2026", "Standard rate of tax, at which health expenses, rent and tuition fees are relieved", 2000, "bps", srcHealth},
		RentCreditMax:   Value{"ie.rent.max.2026", "Rent tax credit: most per person (2024 to 2028)", 100000, "EUR cents", srcRentCredit},
		RentCreditJoint: Value{"ie.rent.joint.2026", "Rent tax credit: most for a jointly assessed couple (2024 to 2028)", 200000, "EUR cents", srcRentCredit},
		RemoteShare:     Value{"ie.remote.share.2026", "Remote working: share of heat, electricity and broadband attributed to working from home, by days worked from home", 3000, "bps", srcRemoteWork},
		TuitionMax:      Value{"ie.tuition.max.2026", "Tuition fees: most counted per course, per person, per academic year", 700000, "EUR cents", srcTuition},
		// Budget 2027 lowers the 2026 disregard, applying once the Finance Act 2026 is enacted (Revenue, published 19 November 2026).
		TuitionFullTime: Value{"ie.tuition.disregard.full.2026", "Tuition fees: disregard per claim with a full-time course (2026, once the Finance Act 2026 is enacted)", 235000, "EUR cents", srcTuition},
		TuitionPartTime: Value{"ie.tuition.disregard.part.2026", "Tuition fees: disregard per claim with part-time courses only (2026, once the Finance Act 2026 is enacted)", 117500, "EUR cents", srcTuition},
		PensionCap:      Value{"ie.pension.cap.2026", "Pension relief: most earnings counted", 11500000, "EUR cents", srcPensionLimits},
		PensionBands: []PensionBand{
			band(30, 1500, "under 30"), band(40, 2000, "30 to 39"), band(50, 2500, "40 to 49"),
			band(55, 3000, "50 to 54"), band(60, 3500, "55 to 59"), band(0, 4000, "60 or over"),
		},
	}
}

// Relief kinds.
const (
	ReliefHealth   = "health"    // health expenses: non-routine dental or other
	ReliefRent     = "rent"      // rent tax credit
	ReliefRemote   = "remote"    // remote working relief
	ReliefTuition  = "tuition"   // third-level tuition fees, per course
	ReliefFlatRate = "flat_rate" // flat-rate employment expenses for an occupation
	ReliefPension  = "pension"   // personal pension contributions not relieved through payroll
)

// ReliefEntry is what the person entered for one claim (amounts in cents).
type ReliefEntry struct {
	ID   string
	Kind string
	// Amount: health expenses paid, rent paid, tuition fees for one course,
	// the flat-rate expense for the occupation, or pension contributions.
	Amount int64
	Refund int64 // health: received or due back from insurance or the HSE
	Dental bool  // health: non-routine dental (Med 2)
	Joint  bool  // rent: jointly assessed couple
	// Remote working: the year's bills, days worked from home, and what the employer paid tax-free.
	HeatElec, Broadband int64
	Days                int
	Allowance           int64
	PartTime            bool  // tuition: a part-time course
	Age                 int   // pension: age at the end of the year
	Earnings            int64 // pension: net relevant earnings
}

// Reliefs is the year's credits and reliefs from the person's entries.
type Reliefs struct {
	Year    int          `json:"year"`
	ClaimBy string       `json:"claim_by"` // the four-year rule
	Expired bool         `json:"expired"`
	Lines   []ReliefLine `json:"lines"`
	Total   money.Amount `json:"total"` // estimated tax saved
	Flags   []Flag       `json:"flags"`
	Rules   []Value      `json:"rules"` // the year's sourced rates and limits the lines cite
	Notice  string       `json:"notice"`
}

// ReliefLine is one kind of claim.
type ReliefLine struct {
	Kind    string       `json:"kind"`
	Label   string       `json:"label"`
	Claimed money.Amount `json:"claimed"` // what was entered, after refunds
	Allowed money.Amount `json:"allowed"` // what the rules allow as the base
	RateBps int64        `json:"rate_bps"`
	Saving  money.Amount `json:"saving"` // estimated tax saved (a credit, or the base at the rate)
	Form12  string       `json:"form12"` // the panel on the 2025 Form 12
	Form11  string       `json:"form11"` // the line on the 2025 Form 11
	Detail  []string     `json:"detail"`
	Entries []string     `json:"entries"`
	Rules   []string     `json:"rules"`
}

// ComputeReliefs works out the credits and reliefs for a year. marginalBps
// is the person's top rate (0 when unknown): reliefs given at the marginal
// rate are then shown without a saving and flagged. today is for the
// four-year rule.
func ComputeReliefs(year int, entries []ReliefEntry, marginalBps int64, today string) (*Reliefs, error) {
	return computeReliefs(year, entries, marginalBps, "", 0, today)
}

// ComputeReliefsBand is ComputeReliefs with the rate worked out from gross pay
// (euro cents) and a rate band: deductions come off the top of the pay.
func ComputeReliefsBand(year int, entries []ReliefEntry, band string, pay int64, today string) (*Reliefs, error) {
	return computeReliefs(year, entries, 0, band, pay, today)
}

func computeReliefs(year int, entries []ReliefEntry, marginalBps int64, band string, pay int64, today string) (*Reliefs, error) {
	out := &Reliefs{Year: year, Lines: []ReliefLine{}, Flags: []Flag{}, Rules: []Value{}, Notice: Notice, Total: eur(0)}
	out.ClaimBy = fmt.Sprintf("%d-12-31", year+4)
	out.Expired = today > out.ClaimBy
	if out.Expired {
		out.Flags = append(out.Flags, Flag{ID: "reliefs.expired", Message: fmt.Sprintf("Claims for %d had to be made by %s (the four-year rule); Revenue cannot repay them now. Source: %s", year, out.ClaimBy, srcFourYear)})
	}
	if len(entries) == 0 {
		return out, nil
	}
	rules, err := For(year)
	if err != nil || rules.Reliefs.StandardRate.ID == "" {
		out.Flags = append(out.Flags, Flag{ID: "reliefs.no-rules", Message: fmt.Sprintf("taxfold has no sourced rates for credits and reliefs in %d, so it lists what you entered without working out the relief.", year)})
		return out, nil
	}
	rr := rules.Reliefs
	out.Rules = rr.all()
	std := rr.StandardRate.Value
	by := map[string][]ReliefEntry{}
	for _, e := range entries {
		by[e.Kind] = append(by[e.Kind], e)
	}
	ids := func(es []ReliefEntry) []string {
		s := make([]string, len(es))
		for i, e := range es {
			s[i] = e.ID
		}
		return s
	}
	left := pay // income not yet taken off by an earlier relief
	marginal := func(l *ReliefLine) {
		if cutoff := rules.Bands.Cutoff[band]; cutoff.ID != "" && pay > 0 {
			take := min(l.Allowed.Minor, left)
			left -= take
			lo, hi := splitAt(left, take, cutoff.Value)
			l.Saving = eur(eur(lo).MulRate(rules.Bands.Standard.Value).Minor + eur(hi).MulRate(rules.Bands.Higher.Value).Minor)
			switch {
			case take == 0:
			case hi == 0:
				l.RateBps = rules.Bands.Standard.Value
			case lo == 0:
				l.RateBps = rules.Bands.Higher.Value
			default:
				l.Detail = append(l.Detail, fmt.Sprintf("From your gross pay: %s is relieved at 20%% and %s at 40%%.", eur(lo), eur(hi)))
			}
			return
		}
		if marginalBps == 0 {
			out.Flags = append(out.Flags, Flag{ID: "reliefs.marginal-unknown." + l.Kind, Message: l.Label + " is relieved at your highest rate of tax, which is not set: set it in settings to see the saving."})
			return
		}
		l.RateBps = marginalBps
		l.Saving = l.Allowed.MulRate(marginalBps)
	}
	add := func(l ReliefLine) {
		if l.Detail == nil {
			l.Detail = []string{}
		}
		if l.Saving.Currency == "" {
			l.Saving = eur(0)
		}
		out.Lines = append(out.Lines, l)
		out.Total.Minor += l.Saving.Minor
	}

	if es := by[ReliefHealth]; len(es) > 0 {
		var dental, other, refund int64
		for _, e := range es {
			if e.Dental {
				dental += e.Amount
			} else {
				other += e.Amount
			}
			refund += e.Refund
		}
		net := max(0, dental+other-refund)
		l := ReliefLine{Kind: ReliefHealth, Label: "Health expenses", Claimed: eur(net), Allowed: eur(net), RateBps: std, Saving: eur(net).MulRate(std),
			Form12: "Panel 78", Form11: "545 to 552", Entries: ids(es), Rules: []string{rr.StandardRate.ID},
			Detail: []string{fmt.Sprintf("Non-routine dental %s, other %s, less %s refunded: %s at 20%%.", eur(dental), eur(other), eur(refund), eur(net)),
				"Keep the receipts (and Form Med 2 for dental) for six years. Nursing home fees are relieved at your highest rate: taxfold does not work those out."}}
		add(l)
	}
	if es := by[ReliefRent]; len(es) > 0 {
		var paid int64
		joint := false
		for _, e := range es {
			paid += e.Amount
			joint = joint || e.Joint
		}
		limit, limitRule := rr.RentCreditMax, rr.RentCreditMax.ID
		if joint {
			limit, limitRule = rr.RentCreditJoint, rr.RentCreditJoint.ID
		}
		credit := min(eur(paid).MulRate(std).Minor, limit.Value)
		add(ReliefLine{Kind: ReliefRent, Label: "Rent tax credit", Claimed: eur(paid), Allowed: eur(paid), RateBps: std, Saving: eur(credit),
			Form12: "Panel 79", Form11: "535", Entries: ids(es), Rules: []string{rr.StandardRate.ID, limitRule},
			Detail: []string{fmt.Sprintf("20%% of %s rent, up to %s: %s.", eur(paid), eur(limit.Value), eur(credit)),
				"Only rent both due and paid in the year counts; not with HAP, RAS or a local authority landlord. It reduces income tax only, not USC or PRSI."}})
	}
	if es := by[ReliefRemote]; len(es) > 0 {
		days := int64(time.Date(year, 12, 31, 0, 0, 0, 0, time.UTC).YearDay())
		var base, heat, broad, allowance int64
		var detail []string
		for _, e := range es {
			bills := e.HeatElec + e.Broadband
			share := money.New(bills*int64(e.Days)/days, "EUR")
			allowed := max(0, share.Minor-e.Allowance)
			cost := money.New(allowed, "EUR").MulRate(rr.RemoteShare.Value)
			base += cost.Minor
			if bills > 0 {
				heat += cost.Minor * e.HeatElec / bills
			}
			allowance += e.Allowance
			detail = append(detail, fmt.Sprintf("(%s bills x %d days / %d - %s from your employer) x 30%% = %s.", eur(bills), e.Days, days, eur(e.Allowance), cost))
		}
		broad = base - heat
		l := ReliefLine{Kind: ReliefRemote, Label: "Remote working relief", Claimed: eur(base), Allowed: eur(base),
			Form12: "Panel 58", Form11: "240(b)(iii)", Entries: ids(es), Rules: []string{rr.RemoteShare.ID},
			Detail: append(detail, fmt.Sprintf("On the form: heat and electricity %s, broadband %s, employer payments %s.", eur(heat), eur(broad), eur(allowance)),
				"Upload the bills with the claim (s114A(6)). Laptops and furniture are not allowable.")}
		marginal(&l)
		add(l)
	}
	if es := by[ReliefTuition]; len(es) > 0 {
		var fees int64
		fullTime := false
		var detail []string
		for _, e := range es {
			c := min(e.Amount, rr.TuitionMax.Value)
			fees += c
			fullTime = fullTime || !e.PartTime
			if c < e.Amount {
				detail = append(detail, fmt.Sprintf("A course's %s is capped at %s.", eur(e.Amount), eur(c)))
			}
		}
		dis := rr.TuitionPartTime
		if fullTime {
			dis = rr.TuitionFullTime
		}
		allowed := max(0, fees-dis.Value)
		add(ReliefLine{Kind: ReliefTuition, Label: "Tuition fees", Claimed: eur(fees), Allowed: eur(allowed), RateBps: std, Saving: eur(allowed).MulRate(std),
			Form12: "Panel 70", Form11: "525", Entries: ids(es), Rules: []string{rr.StandardRate.ID, rr.TuitionMax.ID, dis.ID},
			Detail: append(detail, fmt.Sprintf("%s less one disregard of %s = %s, at 20%%.", eur(fees), eur(dis.Value), eur(allowed)),
				"Include the student contribution; leave out registration, exam and levy charges. The 2026 disregard applies once the Finance Act 2026 is enacted.")})
	}
	if es := by[ReliefFlatRate]; len(es) > 0 {
		var amt int64
		for _, e := range es {
			amt += e.Amount
		}
		l := ReliefLine{Kind: ReliefFlatRate, Label: "Flat-rate expenses", Claimed: eur(amt), Allowed: eur(amt), Form12: "Panel 58", Form11: "240(b)(i)", Entries: ids(es),
			Detail: []string{"The amount for your occupation comes from Revenue's list: " + srcFlatRate}}
		marginal(&l)
		add(l)
	}
	if es := by[ReliefPension]; len(es) > 0 {
		var paid int64
		age, earnings := 0, int64(0)
		for _, e := range es {
			paid += e.Amount
			age, earnings = max(age, e.Age), max(earnings, e.Earnings)
		}
		bands := rr.PensionBands // youngest first; the last has no age limit
		rate := bands[len(bands)-1].Rate
		for _, b := range bands {
			if b.UnderAge != 0 && age < b.UnderAge {
				rate = b.Rate
				break
			}
		}
		limit := eur(min(earnings, rr.PensionCap.Value)).MulRate(rate.Value)
		allowed := min(paid, limit.Minor)
		detail := []string{fmt.Sprintf("At %d, contributions are relieved up to %d%% of earnings of %s (counted up to %s): %s.", age, rate.Value/100, eur(earnings), eur(rr.PensionCap.Value), limit)}
		if paid > allowed {
			detail = append(detail, fmt.Sprintf("%s above the limit is not relieved this year; it can be carried forward to a later year.", eur(paid-allowed)))
		}
		detail = append(detail, "Only contributions not already relieved through payroll (net pay arrangement) go here.")
		l := ReliefLine{Kind: ReliefPension, Label: "Pension contributions (AVC, PRSA, RAC)", Claimed: eur(paid), Allowed: eur(allowed),
			Form12: "Panel 50 to 52", Form11: "506 to 510", Entries: ids(es), Rules: []string{rate.ID, rr.PensionCap.ID}, Detail: detail}
		if age == 0 || earnings == 0 {
			l.Allowed = eur(0)
			out.Flags = append(out.Flags, Flag{ID: "reliefs.pension-incomplete", Message: "Enter your age and earnings with the pension contribution: the limit depends on both."})
		}
		marginal(&l)
		add(l)
	}
	return out, nil
}
