package assist

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
)

const statementSystem = `You read photographed or scanned pages of a bank statement for taxfold, a tool that organises personal tax records. Copy what the pages show; do not calculate, guess or fill gaps.

Reply with ONE JSON object and nothing else:
{
  "institution": "bank name as printed, or empty",
  "currency": "ISO code such as EUR",
  "opening_balance": "balance at the start of the statement period, as printed",
  "closing_balance": "balance at the end of the statement period, as printed",
  "rows": [{"page": 1, "date": "YYYY-MM-DD", "description": "as printed", "amount": "-12.50"}],
  "unreadable": [{"page": 1, "note": "what could not be read"}]
}
Amounts: money out negative, money in positive, digits and a decimal point only. Irish and European statements usually print dates day first. Include every transaction line in page order; leave out balance-only lines. If any line or balance cannot be read, leave it out and add it to "unreadable".`

// StatementPrompt builds the prompt for reading transactions from scanned
// statement pages. imageSHA256s are the hashes of the page images sent with
// it, so the evidence log ties the call to exactly those images.
func StatementPrompt(pages int, imageSHA256s []string) *Prompt {
	p := &Prompt{Rows: pages, System: statementSystem,
		User: fmt.Sprintf("%d scanned statement page(s) follow, in order.", pages)}
	h := sha256.New()
	h.Write([]byte(p.System + "\x00" + p.User))
	for _, s := range imageSHA256s {
		h.Write([]byte("\x00" + s))
	}
	p.SHA256 = hex.EncodeToString(h.Sum(nil))
	return p
}
