package assist

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"slices"
	"strings"
)

var tableTag = regexp.MustCompile(`(?i)#(payments|trades)\b`)

// WithTags tells the model which tables the person tagged in their question,
// as in "biggest ones in #trades".
func WithTags(p *Prompt, question string) *Prompt {
	var tables []string
	for _, m := range tableTag.FindAllStringSubmatch(question, -1) {
		if t := strings.ToLower(m[1]); !slices.Contains(tables, t) {
			tables = append(tables, t)
		}
	}
	if len(tables) == 0 {
		return p
	}
	out := *p
	out.User += "The person tagged these tables with #. Answer with the show tool, querying: " + strings.Join(tables, ", ") + ".\n"
	sum := sha256.Sum256([]byte(out.System + "\x00" + out.User))
	out.SHA256 = hex.EncodeToString(sum[:])
	return &out
}
