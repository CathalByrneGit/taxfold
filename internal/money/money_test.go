package money

import "testing"

func TestParse(t *testing.T) {
	cases := []struct {
		in   string
		want int64
		ok   bool
	}{
		{"1270.00", 127000, true},
		{"1,234.56", 123456, true},
		{"-3.5", -350, true},
		{"+7", 700, true},
		{"0.123", 0, false},
		{"12.", 0, false},
		{"abc", 0, false},
		{"", 0, false},
	}
	for _, c := range cases {
		got, err := Parse(c.in, "eur")
		if (err == nil) != c.ok {
			t.Fatalf("Parse(%q) err=%v, want ok=%v", c.in, err, c.ok)
		}
		if c.ok && (got.Minor != c.want || got.Currency != "EUR") {
			t.Fatalf("Parse(%q) = %+v, want %d EUR", c.in, got, c.want)
		}
	}
}

func TestMulRate(t *testing.T) {
	// Revenue example: taxable gain EUR 2,780 at 33% = EUR 917.40.
	gain := New(278000, "EUR")
	if got := gain.MulRate(3300); got.Minor != 91740 {
		t.Fatalf("got %v, want EUR 917.40", got)
	}
	if got := New(1, "EUR").MulRate(5000); got.Minor != 1 {
		t.Fatalf("half-up rounding: got %d", got.Minor)
	}
	if got := New(-1, "EUR").MulRate(5000); got.Minor != -1 {
		t.Fatalf("half-away rounding: got %d", got.Minor)
	}
}

func TestCurrencyMismatch(t *testing.T) {
	if _, err := New(100, "EUR").Add(New(100, "NOK")); err != ErrCurrencyMismatch {
		t.Fatalf("want ErrCurrencyMismatch, got %v", err)
	}
}

func TestString(t *testing.T) {
	if s := New(-91740, "EUR").String(); s != "EUR -917.40" {
		t.Fatalf("got %q", s)
	}
}

func TestConvertPer(t *testing.T) {
	for _, c := range []struct {
		minor int64
		rate  string
		want  int64
	}{
		{9000, "1.1994", 7504},     // 75.0375... -> 75.04
		{17, "1.1626", 15},         // 0.1462... -> 0.15
		{-16512, "1.1001", -15010}, // -150.095... -> -150.10 (half away from zero)
		{100, "2", 50},
		{1, "2", 1},   // 0.005 -> 0.01
		{-1, "2", -1}, // -0.005 -> -0.01
		{0, "1.5", 0},
		{12345, "1", 12345},
	} {
		got, err := New(c.minor, "USD").ConvertPer(c.rate, "eur")
		if err != nil || got.Minor != c.want || got.Currency != "EUR" {
			t.Errorf("%d / %s = %v, %v; want %d", c.minor, c.rate, got, err, c.want)
		}
	}
	for _, bad := range []string{"", "0", "-1.2", "abc"} {
		if _, err := New(100, "USD").ConvertPer(bad, "EUR"); err == nil {
			t.Errorf("rate %q should fail", bad)
		}
	}
}
