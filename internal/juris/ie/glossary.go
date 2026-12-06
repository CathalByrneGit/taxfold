package ie

import (
	"sort"
	"strings"
)

// Term explains a word taxfold uses, in plain English, with the page it
// comes from. Match lists the spellings to recognise in text; a spelling in
// capitals (CGT) matches only in capitals, any other ignores case.
// Definitions carry no rates: rates live in the rule tables, by year.
type Term struct {
	ID     string   `json:"id"`
	Term   string   `json:"term"`
	Match  []string `json:"match"`
	Text   string   `json:"text"`
	Source string   `json:"source"`
}

const (
	srcIncomeTax = "https://www.revenue.ie/en/jobs-and-pensions/calculating-your-income-tax/how-income-tax-is-calculated.aspx"
	srcPAYE      = "https://www.revenue.ie/en/jobs-and-pensions/what-is-paye/index.aspx"
	srcPRSI      = "https://www.revenue.ie/en/employing-people/paying-your-employees-tax-to-revenue/prsi.aspx"
	srcUSCAbout  = "https://www.revenue.ie/en/jobs-and-pensions/usc/index.aspx"
	srcFunds     = "https://www.revenue.ie/en/tax-professionals/tdm/income-tax-capital-gains-tax-corporation-tax/part-27/27-01a-02.pdf"
	srcCredits   = "https://www.revenue.ie/en/personal-tax-credits-reliefs-and-exemptions/index.aspx"
)

var glossary = []Term{
	{"cgt", "Capital Gains Tax (CGT)", []string{"CGT", "capital gains tax"},
		"Tax on the gain when you sell, swap or give away something you own (shares, crypto, property) for more than it cost you. You report it on Form CG1, Form 11 or Form 12.", srcCGTCalc},
	{"exemption", "Annual exemption", []string{"annual exemption", "personal exemption"},
		"The first part of your net gains each year is free of CGT. It is per person, cannot be passed to a spouse or civil partner, and an unused amount does not carry over to the next year.", srcCGTExempt},
	{"disposal", "Disposal", []string{"disposal", "disposals"},
		"Selling, swapping or giving away an asset. Each disposal is reported on your CGT return, even when no tax is due.", srcCGTCalc},
	{"cost", "Cost (base cost)", []string{"base cost", "cost of acquisition", "CGT cost"},
		"What an asset cost you for CGT: the price paid plus buying fees. The gain is the sale price, less selling fees, minus this cost.", srcCGTCalc},
	{"loss", "Losses carried forward", []string{"losses carried forward", "loss carry-forward", "carried forward"},
		"A capital loss you cannot use in the year it is made is carried forward and set against gains in later years, before the annual exemption.", srcCGTLoss},
	{"fifo", "First in, first out (FIFO)", []string{"FIFO", "first in, first out"},
		"When you sell part of a holding, the shares you bought first are treated as the ones sold, unless the 4-week rule matches newer shares first.", srcS581},
	{"fourweek", "4-week rule", []string{"4-week rule", "four-week rule"},
		"Shares sold are matched first with the same shares bought in the 4 weeks before the sale. A loss is restricted if you buy the same shares back within 4 weeks after: it can only be used against a gain on those shares.", srcS581},
	{"periods", "CGT payment periods", []string{"payment period", "payment periods"},
		"CGT is paid twice a year: tax on gains from 1 January to 30 November is due by 15 December, and on December gains by 31 January. The return itself is due by 31 October of the next year.", srcCGTPayFile},
	{"dirt", "DIRT", []string{"DIRT"},
		"Deposit Interest Retention Tax: tax an Irish bank takes from your interest before paying it. Interest from a bank abroad has none taken, so you declare it and pay the tax yourself.", srcUSCDeposit},
	{"dwt", "DWT", []string{"DWT"},
		"Dividend Withholding Tax: tax an Irish company takes from a dividend before paying it. You are taxed on the dividend before DWT and get the DWT back as a credit.", srcDividends},
	{"exit", "Exit tax", []string{"exit tax"},
		"Tax on gains and income from funds and ETFs based in Ireland or elsewhere in the EU, instead of CGT and income tax. There is no annual exemption and losses cannot be used.", srcFunds},
	{"deemed", "Deemed disposal", []string{"deemed disposal", "deemed disposals"},
		"Every 8 years you hold units in a fund under exit tax, you are treated as having sold them and pay exit tax on the gain, even though you sold nothing. That tax is credited when you sell.", srcFunds},
	{"etf", "ETF", []string{"ETF", "ETFs"},
		"Exchange-traded fund: a fund whose units trade on a stock exchange like shares. Funds based in Ireland or the EU fall under exit tax, not CGT.", srcFunds},
	{"isin", "ISIN", []string{"ISIN"},
		"The 12-character code that identifies a share or fund. Its first two letters are the country it is based in, which decides how a fund is taxed.", srcFunds},
	{"paye", "PAYE", []string{"PAYE"},
		"Pay As You Earn: your employer takes Income Tax, USC and PRSI from your pay and sends it to Revenue.", srcPAYE},
	{"usc", "USC", []string{"USC"},
		"Universal Social Charge: a tax on income, charged in bands, separate from income tax. Deposit interest is not charged USC.", srcUSCAbout},
	{"prsi", "PRSI", []string{"PRSI"},
		"Pay Related Social Insurance: a contribution that funds social welfare payments and the State pension, charged on pay and on some investment income.", srcPRSI},
	{"marginal", "Marginal rate", []string{"marginal rate", "highest rate"},
		"The highest rate of income tax you pay: the standard rate on income in your rate band, the higher rate above it. Extra income such as dividends is taxed at this rate.", srcIncomeTax},
	{"standard", "Standard rate", []string{"standard rate"},
		"The lower rate of income tax. Many reliefs, such as health expenses and tuition fees, are given at this rate whatever rate you pay.", srcIncomeTax},
	{"credit", "Tax credit", []string{"tax credit", "tax credits"},
		"An amount taken off your tax bill directly, such as the rent credit. A relief instead reduces the income you are taxed on, or is given at a set rate.", srcCredits},
	{"fouryear", "Four-year rule", []string{"four-year rule", "four years"},
		"You can claim a refund for a year up to four years after it ends: claims for one year must reach Revenue by 31 December four years later.", srcFourYear},
	{"form12", "Form 12", []string{"Form 12"},
		"The tax return for PAYE employees and pensioners with some other income, such as interest, dividends or gains. Filed through myAccount.", srcWhichReturn},
	{"form11", "Form 11", []string{"Form 11"},
		"The tax return for chargeable persons: the self-employed, and PAYE workers whose other income is above the Form 12 limits. Filed through ROS.", srcWhichReturn},
	{"cg1", "Form CG1", []string{"Form CG1", "CG1"},
		"The CGT return for people who do not otherwise file a return. If you file Form 11, your gains go on it instead.", srcCGTPayFile},
	{"chargeable", "Chargeable person", []string{"chargeable person"},
		"Someone who must file a self-assessed return (Form 11) and pay preliminary tax, for example because their non-PAYE income is above the Form 12 limits.", srcWhichReturn},
	{"treaty", "Treaty rate", []string{"treaty rate", "foreign tax credit"},
		"The most tax a country may take from a dividend paid to an Irish resident under its tax treaty with Ireland. Tax withheld up to that rate is credited against your Irish tax; any more must be reclaimed from that country.", srcForeignTax},
	{"rsu", "RSU", []string{"RSU", "RSUs"},
		"Restricted stock units: shares an employer promises and gives you when they vest. Their market value at vesting is taxed through payroll, and that value is their CGT cost.", srcRSU},
	{"espp", "ESPP", []string{"ESPP"},
		"Employee share purchase plan: you buy your employer's shares at a discount. The discount is taxed through payroll, and the shares' market value on the day is their CGT cost.", srcESPP},
	{"cover", "Sell-to-cover", []string{"sell-to-cover"},
		"Selling some shares on the day they vest to pay the tax on them. It is a disposal, usually with only fees as a gain or loss.", srcRSUManual},
}

// Glossary lists every term, sorted by name.
func Glossary() []Term {
	out := append([]Term{}, glossary...)
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Term) < strings.ToLower(out[j].Term) })
	return out
}
