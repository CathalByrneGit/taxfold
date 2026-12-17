package ie

import "github.com/CathalByrneGit/taxfold/internal/model"

const srcRateBands = "https://www.revenue.ie/en/personal-tax-credits-reliefs-and-exemptions/tax-relief-charts/index.aspx"

// RateBands are the standard rate cut-off points for a year: income up to
// Cutoff[band] is taxed at Standard, the rest at Higher.
type RateBands struct {
	Standard Value
	Higher   Value
	Cutoff   map[string]Value
}

func rateBands2026() RateBands {
	cut := func(id, label string, cents int64) Value {
		return Value{"ie.it.cutoff." + id + ".2026", "20% income tax band, " + label + ": income up to", cents, "EUR cents", srcRateBands}
	}
	return RateBands{
		Standard: Value{"ie.it.rate.standard.2026", "Standard rate of income tax", 2000, "bps", srcRateBands},
		Higher:   Value{"ie.it.rate.higher.2026", "Higher rate of income tax", 4000, "bps", srcRateBands},
		Cutoff: map[string]Value{
			model.BandSingle:       cut("single", "single person", 4400000),
			model.BandSingleParent: cut("single-parent", "single person with the Single Person Child Carer Credit", 4800000),
			model.BandMarriedOne:   cut("married-one", "married or civil partners with one income", 5300000),
		},
	}
}

// splitAt divides amount, lying on top of below, into the part under the
// cut-off and the part over it.
func splitAt(below, amount, cutoff int64) (standard, higher int64) {
	standard = min(amount, max(0, cutoff-below))
	return standard, amount - standard
}

// incomeTaxOn is the income tax, before credits, on amount lying on top of below.
func (b RateBands) incomeTaxOn(below, amount int64, band string) int64 {
	lo, hi := splitAt(below, amount, b.Cutoff[band].Value)
	return eur(lo).MulRate(b.Standard.Value).Minor + eur(hi).MulRate(b.Higher.Value).Minor
}
