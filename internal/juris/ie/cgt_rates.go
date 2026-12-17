package ie

// The main CGT rate fell from 33% to 31% for disposals on or after 7 October
// 2026, so 2026 has two rates.
const (
	cgtRateChange = "2026-10-07"
	// Revenue's notes on TCA 1997 s546(6) and s601(3): where gains are
	// chargeable at two rates, losses and then the annual exemption are set
	// as far as possible against the gains chargeable at the higher rate.
	srcCGTRateOrder = "https://www.revenue.ie/en/tax-professionals/documents/notes-for-guidance/tca/part19.pdf"
)

func cgtRate31() Value {
	return Value{"ie.cgt.rate.from-2026-10-07", "Capital gains tax rate, disposals on or after 7 October 2026", 3100, "bps", srcCGTCalc}
}

// CGTRateOn is the main CGT rate for a disposal on a date in the rules' year.
func (r Rules) CGTRateOn(date string) Value {
	if r.CGTRateFrom != "" && date < r.CGTRateFrom {
		return r.CGTEarlierRate
	}
	return r.CGTRate
}

// cgtCharge splits what is charged between the earlier (higher) and the
// current rate. gains is all chargeable gains, earlier the part of them from
// disposals before the rate changed, and deductions the losses plus the
// exemption, which come off the higher-rate gains first.
func (r Rules) cgtCharge(gains, earlier, deductions int64) (atEarlier, atCurrent int64) {
	charged := max(0, gains-deductions)
	atCurrent = min(charged, gains-earlier)
	return charged - atCurrent, atCurrent
}

func (r Rules) cgtTax(atEarlier, atCurrent int64) int64 {
	t := eur(atCurrent).MulRate(r.CGTRate.Value).Minor
	if atEarlier > 0 {
		t += eur(atEarlier).MulRate(r.CGTEarlierRate.Value).Minor
	}
	return t
}
