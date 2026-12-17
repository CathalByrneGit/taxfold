package ie

import (
	"fmt"

	"github.com/CathalByrneGit/taxfold/internal/model"
)

// Tax years 2022 to 2025. USC and income tax bands changed every year; the
// other rates did not. There is no PRSI rate here: no official page stating
// it for these years has been read, so PRSI is not estimated for them.
const (
	srcUSCManual     = "https://www.revenue.ie/en/tax-professionals/tdm/income-tax-capital-gains-tax-corporation-tax/part-18d/18d-00-01.pdf"
	srcOffshoreRates = "https://www.revenue.ie/en/tax-professionals/tdm/income-tax-capital-gains-tax-corporation-tax/part-27/27-04-01.pdf"
)

func earlier(year int, usc2Width, usc3Width, usc3Rate, single, parent, married int64) Rules {
	r := base(year)
	y := fmt.Sprintf(".%d", year)
	r.DIRTRate = Value{"ie.dirt.rate" + y, "DIRT rate (maximum liability on deposit interest)", 3300, "bps", srcRateBands}
	r.ExitTaxRate = Value{"ie.exit.rate" + y, "Exit tax on funds and ETFs (1 Jan 2015 to 31 Dec 2025)", 4100, "bps", srcOffshoreRates}
	exemptSrc := srcUSCManual
	r.USCExempt = Value{"ie.usc.exempt" + y, "USC: no USC if total income is at or below", 1300000, "EUR cents", exemptSrc}
	band := func(n int, upto, rate int64) USCBand {
		return USCBand{Value{fmt.Sprintf("ie.usc.band%d%s", n, y), "USC band: income up to", upto, "EUR cents", srcUSC},
			Value{fmt.Sprintf("ie.usc.rate%d%s", n, y), "USC rate on the band", rate, "bps", srcUSC}}
	}
	const first = 1201200
	r.USCBands = []USCBand{band(1, first, 50), band(2, first+usc2Width, 200), band(3, first+usc2Width+usc3Width, usc3Rate),
		{Value{}, Value{"ie.usc.rate4" + y, "USC rate on income above the third band", 800, "bps", srcUSC}}}
	cut := func(id, label string, cents int64) Value {
		return Value{"ie.it.cutoff." + id + y, "20% income tax band, " + label + ": income up to", cents, "EUR cents", srcRateBands}
	}
	r.Bands = RateBands{
		Standard: Value{"ie.it.rate.standard" + y, "Standard rate of income tax", 2000, "bps", srcRateBands},
		Higher:   Value{"ie.it.rate.higher" + y, "Higher rate of income tax", 4000, "bps", srcRateBands},
		Cutoff: map[string]Value{
			model.BandSingle:       cut("single", "single person", single),
			model.BandSingleParent: cut("single-parent", "single person with the Single Person Child Carer Credit", parent),
			model.BandMarriedOne:   cut("married-one", "married or civil partners with one income", married),
		},
	}
	return r
}

func init() {
	table[2022] = earlier(2022, 928300, 4874900, 450, 3680000, 4080000, 4580000)
	table[2023] = earlier(2023, 1090800, 4712400, 450, 4000000, 4400000, 4900000)
	table[2024] = earlier(2024, 1374800, 4428400, 400, 4200000, 4600000, 5100000)
	table[2025] = earlier(2025, 1537000, 4266200, 300, 4400000, 4800000, 5300000)
}
