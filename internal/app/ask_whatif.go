package app

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/CathalByrneGit/taxfold/internal/assist"
	"github.com/CathalByrneGit/taxfold/internal/llm"
	"github.com/CathalByrneGit/taxfold/internal/model"
)

var whatIfTool = llm.Tool{
	Name:        "whatif",
	Description: "Work out the tax if the person sold shares, fund units or crypto they hold. Put every holding they want to sell into one call, because sales share one tax exemption. taxfold does the calculation and shows them the result.",
	Parameters: json.RawMessage(`{"type":"object","properties":{"sales":{"type":"array","description":"One entry per holding the person wants to sell","items":{"type":"object","properties":{
		"asset":{"type":"string","description":"The holding, as the person named it, e.g. Apple or BTC"},
		"units":{"type":"string","description":"How much to sell: all, a percentage such as 50%, or a number of units"},
		"price":{"type":"string","description":"Price per unit in euro, only if the person gave one for this holding. Never guess or look up a price."},
		"total":{"type":"string","description":"Total euro received for this holding, only if the person gave that instead of a price per unit"}},
		"required":["asset","units"]}}},"required":["sales"]}`),
}

type whatIfSale struct {
	Asset, Units, Price, Total string
}

var typedNumber = regexp.MustCompile(`\d[\d,]*(?:\.\d+)?`)

func normalTyped(s string) string {
	s = strings.ReplaceAll(strings.TrimRight(s, ","), ",", "")
	if strings.Contains(s, ".") {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	return s
}

// typedNumbers counts the numbers the person wrote. A model will invent a
// plausible price, or reuse one holding's price for another, if it is allowed
// to: each number it passes on has to use up one the person typed.
type typedNumbers map[string]int

func numbersIn(said []string) typedNumbers {
	out := typedNumbers{}
	for _, q := range said {
		for _, n := range typedNumber.FindAllString(q, -1) {
			out[normalTyped(n)]++
		}
	}
	return out
}

func (t typedNumbers) take(value string) bool {
	k := normalTyped(value)
	if t[k] == 0 {
		return false
	}
	t[k]--
	return true
}

func cleanNumber(s string) string {
	return strings.ReplaceAll(strings.TrimSpace(strings.NewReplacer("€", "", "EUR", "").Replace(s)), ",", "")
}

// askWhatIf turns the model's choice of holdings, amounts and prices into one
// calculation. It returns either a result or something to say to the person;
// never a result for only some of the holdings. said is what the person typed
// in this chat.
func (a *App) askWhatIf(calls []llm.ToolCall, said []string) (outcome, error) {
	var sales []whatIfSale
	for _, c := range calls {
		var in struct{ Sales []whatIfSale }
		if err := json.Unmarshal([]byte(c.Arguments), &in); err != nil {
			return outcome{}, fmt.Errorf("the model's what-if request could not be read: %w", err)
		}
		sales = append(sales, in.Sales...)
	}
	if len(sales) == 0 {
		return outcome{Answer: "Which holding would you sell, how much of it, and at what price?"}, nil
	}

	left := numbersIn(said)
	names := a.AssetNames()
	forms := make([]SaleForm, 0, len(sales))
	var unpriced []string
	for _, in := range sales {
		asset, problem := a.findAsset(in.Asset)
		if problem != "" {
			return outcome{Answer: problem}, nil
		}
		label := asset
		if p := names[asset]; p != "" {
			label = p
		}
		form := SaleForm{Asset: asset}
		if p := cleanNumber(in.Price); p != "" && left.take(p) {
			form.Price = p
		} else if t := cleanNumber(in.Total); t != "" && left.take(t) {
			form.Total = t
		} else {
			unpriced = append(unpriced, label)
		}

		howMuch := fmt.Sprintf("How much %s would you sell? Give a number of units, a percentage, or \"all\".", label)
		switch units := strings.ToLower(strings.TrimSpace(in.Units)); {
		case units == "" || units == "all" || units == "100%":
		case strings.HasSuffix(units, "%"):
			pct, err := strconv.Atoi(strings.TrimSpace(strings.TrimSuffix(units, "%")))
			if err != nil || pct < 1 || pct > 100 {
				return outcome{Answer: howMuch}, nil
			}
			held, err := a.heldToday(asset)
			if err != nil {
				return outcome{}, err
			}
			if held <= 0 {
				return outcome{Answer: fmt.Sprintf("taxfold doesn't show any %s held today.", label)}, nil
			}
			// Split the multiplication so large crypto holdings do not overflow.
			form.Qty = qtyStr(held/100*int64(pct) + held%100*int64(pct)/100)
		default:
			if !left.take(cleanNumber(units)) {
				return outcome{Answer: howMuch}, nil
			}
			form.Qty = cleanNumber(units)
		}
		forms = append(forms, form)
	}
	if len(unpriced) > 0 {
		each := ""
		if len(unpriced) > 1 {
			each = " each"
		}
		return outcome{Answer: fmt.Sprintf("What price should I use for %s? Tell me the price per unit%s in euro after fees, for example \"at 210\", or the total you'd receive. I won't guess it.", strings.Join(unpriced, " and "), each)}, nil
	}

	problem := func(err error) (outcome, error) {
		return outcome{Answer: "I couldn't work that out: " + strings.TrimPrefix(err.Error(), "what if: ") + "."}, nil
	}
	if len(forms) == 1 {
		w, err := a.WhatIf(forms[0])
		if err != nil {
			return problem(err)
		}
		w.Name = names[w.Asset]
		return outcome{WhatIf: w}, nil
	}
	m, err := a.WhatIfMany("", forms)
	if err != nil {
		return problem(err)
	}
	for i := range m.Sales {
		m.Sales[i].Name = names[m.Sales[i].Asset]
	}
	return outcome{WhatIfMany: m}, nil
}

// coinTickers are what people call the common coins.
var coinTickers = map[string]string{
	"bitcoin": "BTC", "ethereum": "ETH", "ether": "ETH", "solana": "SOL", "cardano": "ADA",
	"ripple": "XRP", "dogecoin": "DOGE", "litecoin": "LTC", "polkadot": "DOT",
}

// findAsset matches what the person called a holding to the asset in their
// trades: by ticker, ISIN or the product name a broker gave it, exactly or as
// the only one containing it.
func (a *App) findAsset(name string) (string, string) {
	name = strings.TrimSpace(name)
	if t, ok := coinTickers[strings.ToLower(name)]; ok {
		name = t
	}
	products := a.AssetNames()
	seen := map[string]bool{}
	var all, partial, labels []string
	for _, t := range a.trades() {
		if (t.Side != model.Buy && t.Side != model.Reward) || seen[t.Asset] {
			continue
		}
		seen[t.Asset] = true
		if strings.EqualFold(t.Asset, name) {
			return t.Asset, ""
		}
		product := products[t.Asset]
		if product != "" && strings.EqualFold(product, name) {
			return t.Asset, ""
		}
		label := t.Asset
		if product != "" {
			label = product
		}
		all = append(all, label)
		if name != "" && strings.Contains(strings.ToLower(t.Asset+" "+product), strings.ToLower(name)) {
			partial = append(partial, t.Asset)
			labels = append(labels, label)
		}
	}
	switch {
	case len(partial) == 1:
		return partial[0], ""
	case len(partial) > 1:
		return "", "Which one do you mean: " + strings.Join(labels, ", ") + "?"
	case len(all) == 0:
		return "", "You haven't imported any purchases of shares, funds or crypto yet, so there's nothing to work a sale out from."
	}
	return "", fmt.Sprintf("I can't find %q in your purchases. You have: %s.", assist.RedactText(name), strings.Join(all, ", "))
}

func (a *App) heldToday(asset string) (int64, error) {
	date := a.now().Format(model.DateLayout)
	for _, t := range a.trades() {
		if t.Asset == asset && t.Class == model.ClassFund {
			return a.fundHeldOn(asset, date), nil
		}
	}
	res, err := a.Report(a.now().Year())
	if err != nil {
		return 0, err
	}
	for _, h := range res.Holdings {
		if h.Asset == asset {
			return h.Qty, nil
		}
	}
	return 0, nil
}
