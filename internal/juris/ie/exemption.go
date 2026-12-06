package ie

// Note is a piece of guidance with the page it comes from.
type Note struct {
	Text   string `json:"text"`
	Source string `json:"source"`
}

// ExemptionNotes are the rules to know before selling to use the annual
// exemption: what it covers, selling and buying back, and spouses or civil
// partners. Each says only what the source page says; where the source is
// silent taxfold says so rather than deciding (AGENTS.md #7).
func ExemptionNotes() []Note {
	return []Note{
		{"The exemption covers the first €1,270 of your gains each year, after losses. Any part you do not use is lost: it does not carry forward, and you cannot transfer it to your spouse or civil partner.", srcCGTExempt},
		{"Selling to use the exemption and buying the same shares back: the 4-week rule restricts losses, not gains. If you sell again within 4 weeks of buying back, that sale is matched with the shares bought back first.", srcS581},
		{"The 4-week rule covers shares bought and sold by the same person in the same capacity. Revenue's guidance does not say whether shares bought by your spouse or civil partner are caught; taxfold does not decide that. Ask an adviser before relying on it.", srcS581},
		{"If you are jointly assessed, your allowable losses are set against your spouse's or civil partner's gains automatically, which can use up losses you were counting on here. You can apply by 1 April of the following year to keep them. taxfold's tax-free room counts this profile only.", srcCGTLoss},
		{"A gain on shares given to your spouse or civil partner is usually exempt from CGT, with exceptions (for example a transfer to a non-resident spouse or civil partner who is not liable to CGT). taxfold does not work out what such a gift means for their later sale.", srcCGTExempt},
	}
}
