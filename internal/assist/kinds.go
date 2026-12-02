package assist

import (
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/CathalByrneGit/taxfold/internal/model"
)

// MaxKindRecords is the most records one kind suggestion sends: enough to
// be useful, few enough to keep each call small (AGENTS.md #8).
const MaxKindRecords = 40

// maxReason bounds a model's stated reason kept with a queued suggestion.
const maxReason = 200

// kindHelp explains each kind to the model in plain words.
var kindHelp = map[model.Kind]string{
	model.KindTransfer:         "money moved between the person's own accounts; no tax effect",
	model.KindSpending:         "ordinary purchases, bills and outgoings",
	model.KindSalary:           "pay or pension from an employer, already taxed under PAYE",
	model.KindInterest:         "deposit or savings interest",
	model.KindDividendIrish:    "dividend from an Irish-resident company",
	model.KindDividendForeign:  "dividend from a non-Irish company",
	model.KindFundDistribution: "payout from a fund or ETF",
	model.KindFee:              "a bank or broker fee or charge",
	model.KindRefund:           "a refund of an earlier purchase",
	model.KindProceeds:         "cash from selling shares or crypto (taxed as a gain, not income)",
	model.KindOtherIncome:      "other money received that may be taxable (rent, freelance work, gifts...): a person must decide",
}

const kindsSystem = `You help classify bank statement lines for taxfold, a tool that organises personal tax records in Ireland. For each line, choose the kind that best describes it, or "unknown" if you are not confident. A wrong kind can change someone's tax, so when in doubt say "unknown". A person reviews every suggestion before it is used.

Kinds:
%s
- unknown: not sure

Reply with ONE JSON object and nothing else:
{"suggestions": [{"id": "<id from the line>", "kind": "<kind>", "reason": "<a few words>"}]}
Include each id at most once. Use only the ids given.`

// KindsPrompt builds the prompt asking a model to suggest kinds for records,
// sending at most MaxKindRecords of them with descriptions redacted. It
// returns the prompt and the IDs it included.
func KindsPrompt(recs []model.Record) (*Prompt, []string, error) {
	if len(recs) == 0 {
		return nil, nil, fmt.Errorf("no records to suggest kinds for")
	}
	if len(recs) > MaxKindRecords {
		recs = recs[:MaxKindRecords]
	}
	p := &Prompt{Rows: len(recs)}
	ids := make([]string, 0, len(recs))
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	w.Write([]string{"id", "date", "institution", "amount", "description"})
	for _, r := range recs {
		desc, changed := redactCell("description", r.Description)
		if changed {
			p.Redacted++
		}
		w.Write([]string{r.ID, r.Date, r.Institution, r.Amount.String(), desc})
		ids = append(ids, r.ID)
	}
	w.Flush()
	var help []string
	for _, k := range model.Kinds {
		if h, ok := kindHelp[k]; ok {
			help = append(help, fmt.Sprintf("- %s: %s", k, h))
		}
	}
	p.System = fmt.Sprintf(kindsSystem, strings.Join(help, "\n"))
	p.User = fmt.Sprintf("%d statement line(s); money in is positive, money out negative; identifiers redacted:\n\n%s", len(recs), buf.String())
	sum := sha256.Sum256([]byte(p.System + "\x00" + p.User))
	p.SHA256 = hex.EncodeToString(sum[:])
	return p, ids, nil
}

// KindSuggestion is one usable suggestion from a model.
type KindSuggestion struct {
	ID     string     `json:"id"`
	Kind   model.Kind `json:"kind"`
	Reason string     `json:"reason"`
}

// ParseKinds reads a model's reply (the JSON object) and keeps only usable
// suggestions: an ID that was sent, a valid kind other than unknown, each ID
// once. It returns how many were "unknown" and why others were dropped.
func ParseKinds(obj string, sent []string) (keep []KindSuggestion, unsure int, dropped []string, err error) {
	var reply struct {
		Suggestions []struct {
			ID     string `json:"id"`
			Kind   string `json:"kind"`
			Reason string `json:"reason"`
		} `json:"suggestions"`
	}
	if err := json.Unmarshal([]byte(obj), &reply); err != nil {
		return nil, 0, nil, fmt.Errorf("the model's reply is not in the expected shape: %w", err)
	}
	ok := make(map[string]bool, len(sent))
	for _, id := range sent {
		ok[id] = true
	}
	seen := map[string]bool{}
	keep, dropped = []KindSuggestion{}, []string{}
	for _, s := range reply.Suggestions {
		id := strings.TrimSpace(s.ID)
		switch {
		case !ok[id]:
			dropped = append(dropped, fmt.Sprintf("%q was not one of the records sent", id))
			continue
		case seen[id]:
			dropped = append(dropped, fmt.Sprintf("%s suggested more than once; kept the first", id))
			continue
		}
		seen[id] = true
		k, err := model.ParseKind(strings.TrimSpace(s.Kind))
		if err != nil {
			dropped = append(dropped, fmt.Sprintf("%s: %v", id, err))
			continue
		}
		if k == model.KindUnknown {
			unsure++
			continue
		}
		reason := strings.TrimSpace(s.Reason)
		if len(reason) > maxReason {
			reason = reason[:maxReason] + "…"
		}
		keep = append(keep, KindSuggestion{ID: id, Kind: k, Reason: reason})
	}
	return keep, unsure, dropped, nil
}
