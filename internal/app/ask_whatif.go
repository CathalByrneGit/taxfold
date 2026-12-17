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
	Description: "Work out the tax if the person sold shares, fund units or crypto they hold. taxfold does the calculation and shows them the result.",
	Parameters: json.RawMessage(`{"type":"object","properties":{
		"asset":{"type":"string","description":"The holding, as the person named it, e.g. Apple or BTC"},
		"units":{"type":"string","description":"How much to sell: all, a percentage such as 50%, or a number of units"},
		"price":{"type":"string","description":"Price per unit in euro, only if the person gave one. Never guess or look up a price."},
		"total":{"type":"string","description":"Total euro received for the whole sale, only if the person gave that instead of a price per unit"}},
		"required":["asset","units"]}`),
}

type whatIfCall struct {
	Asset, Units, Price, Total string
}

var typedNumber = regexp.MustCompile(`\d[\d,]*(?:\.\d+)?`)

// typed reports whether the number in value is one the person wrote
// themselves. A model will invent a plausible price if it is allowed to.
func typed(value string, said []string) bool {
	norm := func(s string) string {
		s = strings.ReplaceAll(strings.TrimRight(s, ","), ",", "")
		if strings.Contains(s, ".") {
			s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
		}
		return s
	}
	want := norm(value)
	for _, q := range said {
		for _, n := range typedNumber.FindAllString(q, -1) {
			if norm(n) == want {
				return true
			}
		}
	}
	return false
}

// askWhatIf turns the model's choice of holding, amount and price into a
// calculation. It returns either a result or something to say to the person.
// said is what the person typed in this chat.
func (a *App) askWhatIf(call llm.ToolCall, said []string) (string, *WhatIf, error) {
	var in whatIfCall
	if err := json.Unmarshal([]byte(call.Arguments), &in); err != nil {
		return "", nil, fmt.Errorf("the model's what-if request could not be read: %w", err)
	}
	clean := func(s string) string {
		return strings.ReplaceAll(strings.TrimSpace(strings.NewReplacer("€", "", "EUR", "").Replace(s)), ",", "")
	}
	in.Price, in.Total = clean(in.Price), clean(in.Total)
	if in.Price != "" && !typed(in.Price, said) {
		in.Price = ""
	}
	if in.Total != "" && !typed(in.Total, said) {
		in.Total = ""
	}

	asset, problem := a.findAsset(in.Asset)
	if problem != "" {
		return problem, nil, nil
	}
	label := asset
	if p := a.AssetNames()[asset]; p != "" {
		label = p
	}
	if in.Price == "" && in.Total == "" {
		return fmt.Sprintf("What price should I use for %s? Tell me the price per unit in euro after fees, for example \"at 210\", or the total you'd receive. I won't guess it.", label), nil, nil
	}
	if in.Price != "" {
		in.Total = ""
	}

	form := SaleForm{Asset: asset, Price: in.Price, Total: in.Total}
	switch units := strings.ToLower(strings.TrimSpace(in.Units)); {
	case units == "" || units == "all" || units == "100%":
	case strings.HasSuffix(units, "%"):
		pct, err := strconv.Atoi(strings.TrimSpace(strings.TrimSuffix(units, "%")))
		if err != nil || pct < 1 || pct > 100 {
			return fmt.Sprintf("How much %s would you sell? Give a number of units, a percentage, or \"all\".", asset), nil, nil
		}
		held, err := a.heldToday(asset)
		if err != nil {
			return "", nil, err
		}
		if held <= 0 {
			return fmt.Sprintf("taxfold doesn't show any %s held today.", asset), nil, nil
		}
		// Split the multiplication so large crypto holdings do not overflow.
		form.Qty = qtyStr(held/100*int64(pct) + held%100*int64(pct)/100)
	default:
		if !typed(clean(units), said) {
			return fmt.Sprintf("How much %s would you sell? Give a number of units, a percentage, or \"all\".", asset), nil, nil
		}
		form.Qty = clean(units)
	}

	w, err := a.WhatIf(form)
	if err != nil {
		return "I couldn't work that out: " + strings.TrimPrefix(err.Error(), "what if: ") + ".", nil, nil
	}
	w.Name = a.AssetNames()[asset]
	return "", w, nil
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
