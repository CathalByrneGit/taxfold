package assist

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRedactCell(t *testing.T) {
	for _, c := range []struct {
		header, in, want string
		changed          bool
	}{
		{"account number", "IE00EXMP00000000000001", "******************0001", true},
		{"iban", "NL00 BUNQ 0000 0000 01", "**************0001", true},
		{"narrative", "TRANSFER FROM IE29AIBK93115212345678 REF", "TRANSFER FROM ******************5678 REF", true},
		{"narrative", "TO IE29 AIBK 9311 5212 3456 78 RENT", "TO ******************5678 RENT", true},
		{"narrative", "TO NL00 BUNQ 0000 0000 01 SAVINGS", "TO **************0001 SAVINGS", true},
		{"narrative", "CARD 4111 1111 1111 1111 SHOP", "CARD ************1111 SHOP", true},
		{"narrative", "PPS 1234567T REFUND", "PPS ****567T REFUND", true},
		{"date", "2026-01-05", "2026-01-05", false},
		{"date", "05/01/2026", "05/01/2026", false},
		{"amount", "2,900.00", "2,900.00", false},
		{"amount", "-1234.56", "-1234.56", false},
		{"narrative", "EXAMPLE SUPERMARKET 1234", "EXAMPLE SUPERMARKET 1234", false},
		{"account number", "", "", false},
	} {
		got, changed := redactCell(c.header, c.in)
		if got != c.want || changed != c.changed {
			t.Errorf("redactCell(%q, %q) = %q, %v; want %q, %v", c.header, c.in, got, changed, c.want, c.changed)
		}
	}
}

func TestMappingPrompt(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "mappings", "examplebank_2026.csv"))
	if err != nil {
		t.Fatal(err)
	}
	p, err := MappingPrompt(raw)
	if err != nil {
		t.Fatal(err)
	}
	if p.Rows != 5 || p.Redacted != 5 || len(p.SHA256) != 64 {
		t.Fatalf("rows %d redacted %d hash %q", p.Rows, p.Redacted, p.SHA256)
	}
	if strings.Contains(p.User, "IE00EXMP") || !strings.Contains(p.User, "0001") {
		t.Fatal("account numbers must be redacted to their last four characters")
	}
	for _, want := range []string{"transaction date,narrative", "5 Jan 2026", "EXAMPLE EMPLOYER LTD", "\"2,900.00\""} {
		if !strings.Contains(p.User, want) {
			t.Errorf("user prompt lacks %q:\n%s", want, p.User)
		}
	}
	if !strings.Contains(p.System, "fund_distribution") || !strings.Contains(p.System, "ONE JSON object") {
		t.Error("system prompt must list kinds and ask for JSON only")
	}
	again, _ := MappingPrompt(raw)
	if again.SHA256 != p.SHA256 {
		t.Fatal("the prompt must be deterministic so a preview matches what is sent")
	}

	// Only the first SampleRows rows are sent.
	var b strings.Builder
	b.WriteString("date,amount,memo\n")
	for i := 0; i < 50; i++ {
		b.WriteString("2026-01-05,1.00,row\n")
	}
	p, _ = MappingPrompt([]byte(b.String()))
	if p.Rows != SampleRows || strings.Count(p.User, "row\n") != SampleRows {
		t.Fatalf("sent %d rows", p.Rows)
	}
	if _, err := MappingPrompt([]byte("date,amount\n")); err == nil {
		t.Error("a file with no rows has nothing to show")
	}
}
